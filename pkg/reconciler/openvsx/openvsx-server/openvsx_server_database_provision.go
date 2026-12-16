//
// Copyright (c) 2019-2026 Red Hat, Inc.
// This program and the accompanying materials are made
// available under the terms of the Eclipse Public License 2.0
// which is available at https://www.eclipse.org/legal/epl-2.0/
//
// SPDX-License-Identifier: EPL-2.0
//
// Contributors:
//   Red Hat, Inc. - initial API and implementation
//

package openvsxserver

import (
	"fmt"
	"time"

	"github.com/eclipse-che/che-operator/pkg/common/cheerrors"
	"github.com/eclipse-che/che-operator/pkg/common/chelabels"
	"github.com/eclipse-che/che-operator/pkg/common/chetypes"
	"github.com/eclipse-che/che-operator/pkg/common/constants"
	defaults "github.com/eclipse-che/che-operator/pkg/common/operator-defaults"
	"github.com/eclipse-che/che-operator/pkg/common/utils"
	"github.com/eclipse-che/che-operator/pkg/provision/resources"
	openvsxcommon "github.com/eclipse-che/che-operator/pkg/reconciler/openvsx/openvsx-common"
	openvsxdatabase "github.com/eclipse-che/che-operator/pkg/reconciler/openvsx/openvsx-database"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// databaseProvisionScript seeds the OpenVSX publisher and admin users together with the
// personal access tokens the publisher Job and the admin API authenticate with.
//
// ON_ERROR_STOP makes psql exit non-zero on the first failing statement. Without it a
// failed INSERT is only logged, psql still exits 0, and the Job reports Completed while
// openvsx-server is left without any usable token.
const databaseProvisionScript = `
psql \
  -v ON_ERROR_STOP=1 \
  -v user_name="$OPENVSX_USER_NAME" \
  -v user_pat="$OPENVSX_USER_PAT" \
  -v admin_name="$OPENVSX_ADMIN_NAME" \
  -v admin_pat="$OPENVSX_ADMIN_PAT" \
  <<'EOSQL'
INSERT INTO user_data (id, login_name, role)
  VALUES (1001, :'user_name', 'privileged')
  ON CONFLICT (id) DO NOTHING;

INSERT INTO personal_access_token
  (id, user_data, value, active, created_timestamp, accessed_timestamp, description, notified)
  VALUES (1001, 1001, :'user_pat', true, current_timestamp, current_timestamp, 'extensions publisher', false)
  ON CONFLICT (id) DO NOTHING;

INSERT INTO user_data (id, login_name, role)
  VALUES (1002, :'admin_name', 'admin')
  ON CONFLICT (id) DO NOTHING;

INSERT INTO personal_access_token
  (id, user_data, value, active, created_timestamp, accessed_timestamp, description, notified)
  VALUES (1002, 1002, :'admin_pat', true, current_timestamp, current_timestamp, 'Admin API Token', false)
  ON CONFLICT (id) DO NOTHING;
EOSQL`

// syncDatabaseProvisionJob reports whether the Job seeding the OpenVSX users and their
// personal access tokens has completed successfully, creating it when it is missing.
//
// It must only be called once openvsx-server is ready. openvsx-server applies the Flyway
// migrations on startup and they rewrite the schema in place: one migration adds NOT NULL
// columns to personal_access_token and a later one supplies their defaults, so an INSERT
// issued while the migrations run fails with a not-null violation.
func (r *OpenVSXServerReconciler) syncDatabaseProvisionJob(cheCtx *chetypes.CheContext) error {
	job := &batchv1.Job{}
	exists, err := resources.Job.Get(cheCtx, databaseProvisionerComponentName, cheCtx.CheCluster.Namespace, job)
	if err != nil {
		return err
	}

	if exists {
		if !resources.Job.IsFinished(job) {
			return cheerrors.NewNotReadyError(job, 5*time.Second)
		}

		if resources.Job.IsSucceeded(job) {
			return nil
		}

		err = resources.Job.Delete(cheCtx, databaseProvisionerComponentName, cheCtx.CheCluster.Namespace)
		if err != nil {
			return err
		}

		return &cheerrors.RetryError{
			Err:          fmt.Errorf("job %s/%s failed: %s", job.Namespace, job.Name, resources.Job.GetFailureReason(job)),
			Message:      "failed to provision OpenVSX database, recreating the Job",
			RequeueAfter: 5 * time.Second,
		}
	}

	job = r.buildDatabaseProvisionJob(cheCtx)
	if err := resources.Job.Sync(cheCtx, job); err != nil {
		return err
	}

	// The Job has just been created, poll its status until it completes.
	return cheerrors.NewNotReadyError(job, 10*time.Second)
}

func (r *OpenVSXServerReconciler) buildDatabaseProvisionJob(cheCtx *chetypes.CheContext) *batchv1.Job {
	image := defaults.GetOpenVSXDatabaseImage(cheCtx.CheCluster)
	imagePullPolicy := utils.GetPullPolicyFromDockerImage(image)

	labels := chelabels.GetStandardLabels(databaseProvisionerComponentName)

	secretName := openvsxcommon.GetCredentialsSecretName(cheCtx)

	job := &batchv1.Job{
		TypeMeta: metav1.TypeMeta{
			Kind:       "Job",
			APIVersion: batchv1.SchemeGroupVersion.String(),
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:      databaseProvisionerComponentName,
			Namespace: cheCtx.CheCluster.Namespace,
			Labels:    labels,
		},
		Spec: batchv1.JobSpec{
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels: labels,
				},
				Spec: corev1.PodSpec{
					InitContainers: []corev1.Container{
						{
							Name:            databaseProvisionerComponentName + "-init",
							Image:           image,
							ImagePullPolicy: corev1.PullPolicy(imagePullPolicy),
							Env: []corev1.EnvVar{
								{
									Name:  "PGHOST",
									Value: openvsxdatabase.ComponentName,
								},
								utils.EnvVarFromSecret("PGDATABASE", secretName, "database-name"),
								utils.EnvVarFromSecret("PGUSER", secretName, "database-user"),
								utils.EnvVarFromSecret("PGPASSWORD", secretName, "database-password"),
							},
							Resources: corev1.ResourceRequirements{
								Requests: corev1.ResourceList{
									corev1.ResourceMemory: resource.MustParse(jobMemoryRequest),
									corev1.ResourceCPU:    resource.MustParse(jobCpuRequest),
								},
								Limits: corev1.ResourceList{
									corev1.ResourceMemory: resource.MustParse(jobMemoryLimit),
									corev1.ResourceCPU:    resource.MustParse(jobCpuLimit),
								},
							},
							// The schema is created by openvsx-server, which the caller has already
							// waited for. This only guards against acting on a stale readiness status.
							Command: []string{"sh", "-c",
								`until psql -c "SELECT 1 FROM user_data LIMIT 0" 2>/dev/null; do echo "Waiting for the OpenVSX schema..."; sleep 5; done`,
							},
						},
					},
					Containers: []corev1.Container{
						{
							Name:            databaseProvisionerComponentName,
							Image:           image,
							ImagePullPolicy: corev1.PullPolicy(imagePullPolicy),
							Env: []corev1.EnvVar{
								{
									Name:  "PGHOST",
									Value: openvsxdatabase.ComponentName,
								},
								utils.EnvVarFromSecret("PGDATABASE", secretName, "database-name"),
								utils.EnvVarFromSecret("PGUSER", secretName, "database-user"),
								utils.EnvVarFromSecret("PGPASSWORD", secretName, "database-password"),
								utils.EnvVarFromSecret("OPENVSX_USER_NAME", secretName, "openvsx-publisher-name"),
								utils.EnvVarFromSecret("OPENVSX_USER_PAT", secretName, "openvsx-publisher-token"),
								utils.EnvVarFromSecret("OPENVSX_ADMIN_NAME", secretName, "openvsx-admin-name"),
								utils.EnvVarFromSecret("OPENVSX_ADMIN_PAT", secretName, "openvsx-admin-token"),
							},
							Resources: corev1.ResourceRequirements{
								Requests: corev1.ResourceList{
									corev1.ResourceMemory: resource.MustParse(jobMemoryRequest),
									corev1.ResourceCPU:    resource.MustParse(jobCpuRequest),
								},
								Limits: corev1.ResourceList{
									corev1.ResourceMemory: resource.MustParse(jobMemoryLimit),
									corev1.ResourceCPU:    resource.MustParse(jobCpuLimit),
								},
							},
							Command: []string{"sh", "-c", databaseProvisionScript},
						},
					},
					RestartPolicy:                 corev1.RestartPolicyNever,
					TerminationGracePeriodSeconds: new(int64(30)),
				},
			},
			Parallelism:  new(int32(1)),
			BackoffLimit: new(int32(3)),
			Completions:  new(int32(1)),
			// Keep a finished Job around long enough for the operator to observe its outcome
			// and for its logs to be readable when provisioning failed.
			TTLSecondsAfterFinished: new(int32(300)),
			ActiveDeadlineSeconds:   new(int64(300)),
		},
	}

	resources.Pod.EnsureSecurityStandards(
		&job.Spec.Template.Spec,
		constants.DefaultSecurityContextRunAsUser,
		constants.DefaultSecurityContextFsGroup,
	)

	return job
}

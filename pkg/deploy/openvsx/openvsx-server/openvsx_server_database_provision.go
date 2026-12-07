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

package openvsx_server

import (
	"time"

	"github.com/eclipse-che/che-operator/pkg/common/chetypes"
	"github.com/eclipse-che/che-operator/pkg/common/constants"
	defaults "github.com/eclipse-che/che-operator/pkg/common/operator-defaults"
	"github.com/eclipse-che/che-operator/pkg/common/utils"
	"github.com/eclipse-che/che-operator/pkg/deploy"
	"github.com/eclipse-che/che-operator/pkg/deploy/openvsx"
	"github.com/eclipse-che/che-operator/pkg/provision/resources"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
)

// databaseProvisionRequeueDelay is how often the provision Job is polled: it is not
// watched by the controller, so nothing re-triggers a reconcile when it completes.
const databaseProvisionRequeueDelay = 5 * time.Second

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

// syncDatabaseProvisioned reports whether the Job seeding the OpenVSX users and their
// personal access tokens has completed successfully, creating it when it is missing.
//
// It must only be called once openvsx-server is ready. openvsx-server applies the Flyway
// migrations on startup and they rewrite the schema in place: one migration adds NOT NULL
// columns to personal_access_token and a later one supplies their defaults, so an INSERT
// issued while the migrations run fails with a not-null violation.
func (r *OpenVSXServerReconciler) syncDatabaseProvisioned(cheCtx *chetypes.CheContext) (reconcile.Result, bool, error) {
	job := &batchv1.Job{}
	exists, err := resources.Job.Get(
		cheCtx,
		constants.OpenVSXDatabaseProvisionJobName,
		cheCtx.CheCluster.Namespace,
		job,
	)
	if err != nil {
		return reconcile.Result{}, false, err
	}

	if exists {
		if !resources.Job.IsFinished(job) {
			return reconcile.Result{RequeueAfter: databaseProvisionRequeueDelay}, false, nil
		}

		if resources.Job.IsSucceeded(job) {
			return reconcile.Result{}, true, nil
		}

		// Every statement is ON CONFLICT DO NOTHING, so the Job is safe to repeat.
		// Delete the failed one to have it recreated and retried on the next reconcile.
		logger.Info(
			"OpenVSX database provision Job failed, recreating it",
			"Name", constants.OpenVSXDatabaseProvisionJobName,
			"Reason", resources.Job.GetFailureReason(job),
		)

		err = resources.Job.Delete(cheCtx, constants.OpenVSXDatabaseProvisionJobName, cheCtx.CheCluster.Namespace)
		if err != nil {
			return reconcile.Result{}, false, err
		}

		return reconcile.Result{RequeueAfter: databaseProvisionRequeueDelay}, false, nil
	}

	if err := resources.Job.Sync(cheCtx, getDatabaseProvisionJobSpec(cheCtx)); err != nil {
		return reconcile.Result{}, false, err
	}

	// The Job has just been created, poll its status until it completes.
	return reconcile.Result{RequeueAfter: databaseProvisionRequeueDelay}, false, nil
}

func getDatabaseProvisionJobSpec(cheCtx *chetypes.CheContext) *batchv1.Job {
	image := defaults.GetOpenVSXDatabaseImage(cheCtx.CheCluster)
	imagePullPolicy := utils.GetPullPolicyFromDockerImage(image)

	labels := deploy.GetLabels(constants.OpenVSXDatabaseProvisionJobName)

	secretName := openvsx.GetCredentialsSecretName(cheCtx)

	job := &batchv1.Job{
		TypeMeta: metav1.TypeMeta{
			Kind:       "Job",
			APIVersion: batchv1.SchemeGroupVersion.String(),
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:      constants.OpenVSXDatabaseProvisionJobName,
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
							Name:            constants.OpenVSXDatabaseProvisionJobName + "-init",
							Image:           image,
							ImagePullPolicy: corev1.PullPolicy(imagePullPolicy),
							Env: []corev1.EnvVar{
								{
									Name:  "PGHOST",
									Value: constants.OpenVSXDatabaseComponentName,
								},
								utils.EnvVarFromSecret("PGDATABASE", secretName, "database-name"),
								utils.EnvVarFromSecret("PGUSER", secretName, "database-user"),
								utils.EnvVarFromSecret("PGPASSWORD", secretName, "database-password"),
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
							Name:            constants.OpenVSXDatabaseProvisionJobName,
							Image:           image,
							ImagePullPolicy: corev1.PullPolicy(imagePullPolicy),
							Env: []corev1.EnvVar{
								{
									Name:  "PGHOST",
									Value: constants.OpenVSXDatabaseComponentName,
								},
								utils.EnvVarFromSecret("PGDATABASE", secretName, "database-name"),
								utils.EnvVarFromSecret("PGUSER", secretName, "database-user"),
								utils.EnvVarFromSecret("PGPASSWORD", secretName, "database-password"),
								utils.EnvVarFromSecret("OPENVSX_USER_NAME", secretName, "openvsx-publisher-name"),
								utils.EnvVarFromSecret("OPENVSX_USER_PAT", secretName, "openvsx-publisher-token"),
								utils.EnvVarFromSecret("OPENVSX_ADMIN_NAME", secretName, "openvsx-admin-name"),
								utils.EnvVarFromSecret("OPENVSX_ADMIN_PAT", secretName, "openvsx-admin-token"),
							},
							Command: []string{"sh", "-c", databaseProvisionScript},
						},
					},
					RestartPolicy:                 corev1.RestartPolicyNever,
					TerminationGracePeriodSeconds: ptr.To(int64(30)),
				},
			},
			Parallelism:  ptr.To(int32(1)),
			BackoffLimit: ptr.To(int32(3)),
			Completions:  ptr.To(int32(1)),
			// Keep a finished Job around long enough for the operator to observe its outcome
			// and for its logs to be readable when provisioning failed.
			TTLSecondsAfterFinished: ptr.To(int32(300)),
			ActiveDeadlineSeconds:   ptr.To(int64(300)),
		},
	}

	resources.Pod.EnsureSecurityStandards(
		&job.Spec.Template.Spec,
		constants.DefaultSecurityContextRunAsUser,
		constants.DefaultSecurityContextFsGroup,
	)

	return job
}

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
	"fmt"
	"strings"

	"github.com/eclipse-che/che-operator/pkg/common/chetypes"
	"github.com/eclipse-che/che-operator/pkg/common/constants"
	"github.com/eclipse-che/che-operator/pkg/common/diffs"
	defaults "github.com/eclipse-che/che-operator/pkg/common/operator-defaults"
	"github.com/eclipse-che/che-operator/pkg/common/utils"
	"github.com/eclipse-che/che-operator/pkg/deploy"
	"github.com/eclipse-che/che-operator/pkg/deploy/openvsx"
	"github.com/eclipse-che/che-operator/pkg/deploy/tls"
	"github.com/eclipse-che/che-operator/pkg/provision/clientwrapper"
	"github.com/eclipse-che/che-operator/pkg/provision/resources"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
)

func (r *OpenVSXServerReconciler) syncExtensionUpdateCronJob(cheCtx *chetypes.CheContext) error {
	if !cheCtx.CheCluster.IsExtensionAutoUpdateEnabled() {
		return deleteExtensionUpdateCronJob(cheCtx)
	}

	cronJob, err := r.getExtensionUpdateCronJobSpec(cheCtx)
	if err != nil {
		return fmt.Errorf("failed to get extension update CronJob spec: %w", err)
	}

	if err := controllerutil.SetControllerReference(cheCtx.CheCluster, cronJob, cheCtx.ClusterAPI.Scheme); err != nil {
		return fmt.Errorf("failed to set controller reference on CronJob %s/%s: %w", cronJob.Namespace, cronJob.Name, err)
	}

	if err := cheCtx.ClusterAPI.ClientWrapper.Sync(
		cheCtx.Context,
		cronJob,
		&clientwrapper.SyncOptions{DiffOpts: diffs.CronJob},
	); err != nil {
		return fmt.Errorf("failed to sync CronJob %s/%s: %w", cronJob.Namespace, cronJob.Name, err)
	}

	return nil
}

func (r *OpenVSXServerReconciler) getExtensionUpdateCronJobSpec(cheCtx *chetypes.CheContext) (*batchv1.CronJob, error) {
	autoUpdate := cheCtx.CheCluster.Spec.Components.OpenVSXRegistry.ExtensionAutoUpdate
	if autoUpdate == nil {
		return nil, fmt.Errorf("failed to get extension update CronJob spec: ExtensionAutoUpdate is nil")
	}

	schedule := constants.DefaultExtensionAutoUpdateSchedule
	if autoUpdate.Schedule != nil && *autoUpdate.Schedule != "" {
		schedule = *autoUpdate.Schedule
	}

	image := defaults.GetOpenVSXImage(cheCtx.CheCluster)
	imagePullPolicy := utils.GetPullPolicyFromDockerImage(image)

	labels := deploy.GetLabels(constants.OpenVSXServerExtensionUpdateCronJobName)
	credentialsSecret := openvsx.GetCredentialsSecretName(cheCtx)

	env := []corev1.EnvVar{
		{
			Name:  "OVSX_REGISTRY_URL",
			Value: openvsx.GetOpenVSXServerServiceURL(cheCtx),
		},
		{
			Name:  "OVSX_FORWARDED_HOST",
			Value: cheCtx.CheHost,
		},
		utils.EnvVarFromSecret("OVSX_PAT", credentialsSecret, "openvsx-publisher-token"),
	}
	env = append(env, cheCtx.Proxy.AsEnvVars()...)

	if autoUpdate.VSCodeEngineVersion != nil && *autoUpdate.VSCodeEngineVersion != "" {
		env = append(env, corev1.EnvVar{
			Name:  "VSCODE_ENGINE_VERSION",
			Value: *autoUpdate.VSCodeEngineVersion,
		})
	}

	if len(autoUpdate.ExcludedExtensions) > 0 {
		env = append(env, corev1.EnvVar{
			Name:  "EXCLUDE_EXTENSIONS",
			Value: strings.Join(autoUpdate.ExcludedExtensions, ","),
		})
	}

	cronJob := &batchv1.CronJob{
		TypeMeta: metav1.TypeMeta{
			Kind:       "CronJob",
			APIVersion: batchv1.SchemeGroupVersion.String(),
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:      constants.OpenVSXServerExtensionUpdateCronJobName,
			Namespace: cheCtx.CheCluster.Namespace,
			Labels:    labels,
		},
		Spec: batchv1.CronJobSpec{
			Schedule:                   schedule,
			ConcurrencyPolicy:          batchv1.ForbidConcurrent,
			Suspend:                    ptr.To(false),
			SuccessfulJobsHistoryLimit: ptr.To(int32(1)),
			FailedJobsHistoryLimit:     ptr.To(int32(3)),
			JobTemplate: batchv1.JobTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels: labels,
				},
				Spec: batchv1.JobSpec{
					Template: corev1.PodTemplateSpec{
						ObjectMeta: metav1.ObjectMeta{
							Labels: labels,
						},
						Spec: corev1.PodSpec{
							Containers: []corev1.Container{
								{
									Name:            constants.OpenVSXServerExtensionUpdateCronJobName,
									Image:           image,
									ImagePullPolicy: corev1.PullPolicy(imagePullPolicy),
									VolumeMounts: []corev1.VolumeMount{
										{
											Name:      "extensions",
											MountPath: "/home/openvsx/extensions",
											ReadOnly:  true,
										},
									},
									Env: env,
									Resources: corev1.ResourceRequirements{
										Requests: corev1.ResourceList{
											corev1.ResourceMemory: resource.MustParse(constants.OpenVSXExtensionJobMemoryRequest),
											corev1.ResourceCPU:    resource.MustParse(constants.OpenVSXExtensionJobCpuRequest),
										},
										Limits: corev1.ResourceList{
											corev1.ResourceMemory: resource.MustParse(constants.OpenVSXExtensionJobMemoryLimit),
											corev1.ResourceCPU:    resource.MustParse(constants.OpenVSXExtensionJobCpuLimit),
										},
									},
									Command: []string{"/home/openvsx/update-extensions.sh", "/home/openvsx/extensions/extensions.list"},
								},
							},
							Volumes: []corev1.Volume{
								{
									Name:         "extensions",
									VolumeSource: resources.VolumeSource.FromConfigMap(constants.OpenVSXServerExtensionsConfigMapName),
								},
							},
							RestartPolicy:                 corev1.RestartPolicyNever,
							TerminationGracePeriodSeconds: ptr.To(int64(30)),
						},
					},
					Parallelism:           ptr.To(int32(1)),
					BackoffLimit:          ptr.To(int32(3)),
					Completions:           ptr.To(int32(1)),
					ActiveDeadlineSeconds: ptr.To(int64(1800)),
				},
			},
		},
	}

	tls.ProvisionMergedCABundle(
		cheCtx,
		&cronJob.Spec.JobTemplate.Spec.Template.Spec,
		&cronJob.Spec.JobTemplate.Spec.Template.Spec.Containers[0],
	)

	resources.Pod.EnsureSecurityStandards(
		&cronJob.Spec.JobTemplate.Spec.Template.Spec,
		constants.DefaultSecurityContextRunAsUser,
		constants.DefaultSecurityContextFsGroup,
	)

	return cronJob, nil
}

func deleteExtensionUpdateCronJob(cheCtx *chetypes.CheContext) error {
	cronJobKey := types.NamespacedName{
		Name:      constants.OpenVSXServerExtensionUpdateCronJobName,
		Namespace: cheCtx.CheCluster.Namespace,
	}

	if err := cheCtx.ClusterAPI.ClientWrapper.DeleteByKeyIgnoreNotFound(
		cheCtx.Context,
		cronJobKey,
		&batchv1.CronJob{},
		client.PropagationPolicy(metav1.DeletePropagationBackground),
	); err != nil {
		return fmt.Errorf("failed to delete CronJob %s/%s: %w", cronJobKey.Namespace, cronJobKey.Name, err)
	}

	return nil
}

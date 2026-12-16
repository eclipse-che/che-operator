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
	"strings"

	"github.com/eclipse-che/che-operator/pkg/common/chelabels"
	"github.com/eclipse-che/che-operator/pkg/common/chetypes"
	"github.com/eclipse-che/che-operator/pkg/common/constants"
	defaults "github.com/eclipse-che/che-operator/pkg/common/operator-defaults"
	"github.com/eclipse-che/che-operator/pkg/common/utils"
	"github.com/eclipse-che/che-operator/pkg/provision/resources"
	openvsxcommon "github.com/eclipse-che/che-operator/pkg/reconciler/openvsx/openvsx-common"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"
)

func (r *OpenVSXServerReconciler) syncExtensionsAutoUpdateCronJob(cheCtx *chetypes.CheContext) error {
	cronJob, err := r.buildExtensionsAutoUpdateCronJob(cheCtx)
	if err != nil {
		return fmt.Errorf("failed to get extension update CronJob spec: %w", err)
	}

	return resources.CronJob.Sync(cheCtx, cronJob)
}

func (r *OpenVSXServerReconciler) buildExtensionsAutoUpdateCronJob(cheCtx *chetypes.CheContext) (*batchv1.CronJob, error) {
	autoUpdate := cheCtx.CheCluster.Spec.Components.OpenVSXRegistry.ExtensionAutoUpdate

	schedule := extensionAutoUpdaterSchedule
	if autoUpdate.Schedule != nil && *autoUpdate.Schedule != "" {
		schedule = *autoUpdate.Schedule
	}

	image := defaults.GetOpenVSXImage(cheCtx.CheCluster)
	imagePullPolicy := utils.GetPullPolicyFromDockerImage(image)

	labels := chelabels.GetStandardLabels(extensionAutoUpdaterComponentName)

	env := r.collectExtensionsAutoUpdateEnvVars(cheCtx)

	cronJob := &batchv1.CronJob{
		TypeMeta: metav1.TypeMeta{
			Kind:       "CronJob",
			APIVersion: batchv1.SchemeGroupVersion.String(),
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:      extensionAutoUpdaterComponentName,
			Namespace: cheCtx.CheCluster.Namespace,
			Labels:    labels,
		},
		Spec: batchv1.CronJobSpec{
			Schedule:                   schedule,
			ConcurrencyPolicy:          batchv1.ForbidConcurrent,
			Suspend:                    new(false),
			SuccessfulJobsHistoryLimit: new(int32(1)),
			FailedJobsHistoryLimit:     new(int32(3)),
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
									Name:            extensionAutoUpdaterComponentName,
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
											corev1.ResourceMemory: resource.MustParse(jobMemoryRequest),
											corev1.ResourceCPU:    resource.MustParse(jobCpuRequest),
										},
										Limits: corev1.ResourceList{
											corev1.ResourceMemory: resource.MustParse(jobMemoryLimit),
											corev1.ResourceCPU:    resource.MustParse(jobCpuLimit),
										},
									},
									Command: []string{"/home/openvsx/update-extensions.sh", "/home/openvsx/extensions/extensions.list"},
								},
							},
							Volumes: []corev1.Volume{
								{
									Name:         "extensions",
									VolumeSource: resources.VolumeSource.FromConfigMap(extensionsConfigMapName),
								},
							},
							RestartPolicy:                 corev1.RestartPolicyNever,
							TerminationGracePeriodSeconds: new(int64(30)),
						},
					},
					Parallelism:           new(int32(1)),
					BackoffLimit:          new(int32(3)),
					Completions:           new(int32(1)),
					ActiveDeadlineSeconds: new(int64(1800)),
				},
			},
		},
	}

	resources.Pod.EnsureSecurityStandards(
		&cronJob.Spec.JobTemplate.Spec.Template.Spec,
		constants.DefaultSecurityContextRunAsUser,
		constants.DefaultSecurityContextFsGroup,
	)

	return cronJob, nil
}

func (r *OpenVSXServerReconciler) collectExtensionsAutoUpdateEnvVars(cheCtx *chetypes.CheContext) []corev1.EnvVar {
	autoUpdate := cheCtx.CheCluster.Spec.Components.OpenVSXRegistry.ExtensionAutoUpdate
	credentialsSecret := openvsxcommon.GetCredentialsSecretName(cheCtx)

	env := []corev1.EnvVar{
		{
			Name:  "OVSX_REGISTRY_URL",
			Value: getOpenVSXInternalURL(cheCtx),
		},
		{
			Name:  "OVSX_FORWARDED_HOST",
			Value: cheCtx.CheHost,
		},
		utils.EnvVarFromSecret("OVSX_PAT", credentialsSecret, "openvsx-publisher-token"),
	}
	env = append(env, cheCtx.Proxy.AsEnvVars()...)

	if ptr.Deref(autoUpdate.VSCodeEngineVersion, "") != "" {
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

	return env
}

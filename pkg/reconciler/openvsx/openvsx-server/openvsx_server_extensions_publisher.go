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
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func (r *OpenVSXServerReconciler) syncDefaultExtensionsConfig(cheCtx *chetypes.CheContext) error {
	cm := &corev1.ConfigMap{
		TypeMeta: metav1.TypeMeta{
			Kind:       "ConfigMap",
			APIVersion: "v1",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:      publisherExtensionsConfigMapName,
			Namespace: cheCtx.CheCluster.Namespace,
			Labels:    chelabels.GetStandardLabels(serverComponentName),
		},
		Data: map[string]string{
			"extensions.list": "",
		},
	}

	return client.IgnoreAlreadyExists(resources.ConfigMap.Create(cheCtx, cm))
}

func (r *OpenVSXServerReconciler) syncExtensions(cheCtx *chetypes.CheContext) error {
	image := defaults.GetOpenVSXImage(cheCtx.CheCluster)
	imagePullPolicy := utils.GetPullPolicyFromDockerImage(image)

	labels := chelabels.GetStandardLabels(publisherExtensionsComponentName)

	credentialsSecret := openvsxcommon.GetCredentialsSecretName(cheCtx)

	job := &batchv1.Job{
		TypeMeta: metav1.TypeMeta{
			Kind:       "Job",
			APIVersion: batchv1.SchemeGroupVersion.String(),
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:      publisherExtensionsComponentName,
			Namespace: cheCtx.CheCluster.Namespace,
			Labels:    labels,
		},
		Spec: batchv1.JobSpec{
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels: labels,
				},
				Spec: corev1.PodSpec{
					Containers: []corev1.Container{
						{
							Name:            publisherExtensionsComponentName,
							Image:           image,
							ImagePullPolicy: corev1.PullPolicy(imagePullPolicy),
							VolumeMounts: []corev1.VolumeMount{
								{
									Name:      "extensions",
									MountPath: "/home/openvsx/extensions",
									ReadOnly:  true,
								},
							},
							Env: append([]corev1.EnvVar{
								{
									Name:  "OVSX_REGISTRY_URL",
									Value: getOpenVSXServiceURL(cheCtx),
								},
								{
									Name:  "OVSX_FORWARDED_HOST",
									Value: cheCtx.CheHost,
								},
								utils.EnvVarFromSecret("OVSX_PAT", credentialsSecret, "openvsx-publisher-token"),
							}, cheCtx.Proxy.AsEnvVars()...),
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
							Command: []string{"/home/openvsx/publish-extensions.sh", "/home/openvsx/extensions/extensions.list"},
						},
					},
					Volumes: []corev1.Volume{
						{
							Name:         "extensions",
							VolumeSource: resources.VolumeSource.FromConfigMap(publisherExtensionsConfigMapName),
						},
					},
					RestartPolicy:                 corev1.RestartPolicyNever,
					TerminationGracePeriodSeconds: new(int64(30)),
				},
			},
			Parallelism:             new(int32(1)),
			BackoffLimit:            new(int32(3)),
			Completions:             new(int32(1)),
			TTLSecondsAfterFinished: new(int32(300)),
			ActiveDeadlineSeconds:   new(int64(1800)),
		},
	}

	resources.Pod.EnsureSecurityStandards(
		&job.Spec.Template.Spec,
		constants.DefaultSecurityContextRunAsUser,
		constants.DefaultSecurityContextFsGroup,
	)

	return client.IgnoreAlreadyExists(resources.Job.Sync(cheCtx, job))
}

func (r *OpenVSXServerReconciler) getExtensionsVersion(cheCtx *chetypes.CheContext) (string, error) {
	cm := &corev1.ConfigMap{}
	exists, err := resources.ConfigMap.Get(cheCtx, publisherExtensionsConfigMapName, cheCtx.CheCluster.Namespace, cm)
	if !exists {
		return "", err
	}

	return cm.ResourceVersion, nil
}

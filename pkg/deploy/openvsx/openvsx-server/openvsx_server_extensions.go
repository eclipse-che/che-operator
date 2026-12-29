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

	"github.com/eclipse-che/che-operator/pkg/common/chetypes"
	"github.com/eclipse-che/che-operator/pkg/common/constants"
	defaults "github.com/eclipse-che/che-operator/pkg/common/operator-defaults"
	"github.com/eclipse-che/che-operator/pkg/common/utils"
	"github.com/eclipse-che/che-operator/pkg/deploy"
	"github.com/eclipse-che/che-operator/pkg/deploy/openvsx"
	"github.com/eclipse-che/che-operator/pkg/deploy/tls"
	"github.com/eclipse-che/che-operator/pkg/provision/clientwrapper"
	"github.com/eclipse-che/che-operator/pkg/provision/resources"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
)

func (r *OpenVSXServerReconciler) syncDefaultExtensionsConfig(cheCtx *chetypes.CheContext) error {
	cm := &corev1.ConfigMap{
		TypeMeta: metav1.TypeMeta{
			Kind:       "ConfigMap",
			APIVersion: "v1",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:      constants.OpenVSXServerExtensionsConfigMapName,
			Namespace: cheCtx.CheCluster.Namespace,
			Labels:    deploy.GetLabels(constants.OpenVSXServerComponentName),
		},
		Data: map[string]string{
			"extensions.list": "",
		},
	}

	if err := controllerutil.SetControllerReference(cheCtx.CheCluster, cm, cheCtx.ClusterAPI.Scheme); err != nil {
		return err
	}

	return cheCtx.ClusterAPI.ClientWrapper.CreateIfNotExists(cheCtx.Context, cm)
}

func (r *OpenVSXServerReconciler) getExtensionsVersion(cheCtx *chetypes.CheContext) (string, error) {
	cm := &corev1.ConfigMap{}
	exists, err := cheCtx.ClusterAPI.ClientWrapper.GetIgnoreNotFound(
		cheCtx.Context,
		types.NamespacedName{
			Name:      constants.OpenVSXServerExtensionsConfigMapName,
			Namespace: cheCtx.CheCluster.Namespace,
		},
		cm,
	)
	if err != nil {
		return "", fmt.Errorf("failed to get ConfigMap: %w", err)
	}
	if !exists {
		return "", nil
	}

	return cm.ResourceVersion, nil
}

func (r *OpenVSXServerReconciler) syncExtensions(cheCtx *chetypes.CheContext) (bool, error) {
	image := defaults.GetOpenVSXImage(cheCtx.CheCluster)
	imagePullPolicy := utils.GetPullPolicyFromDockerImage(image)

	labels := deploy.GetLabels(constants.OpenVSXServerExtensionPublishJobName)

	credentialsSecret := openvsx.GetCredentialsSecretName(cheCtx)

	job := &batchv1.Job{
		TypeMeta: metav1.TypeMeta{
			Kind:       "Job",
			APIVersion: batchv1.SchemeGroupVersion.String(),
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:      constants.OpenVSXServerExtensionPublishJobName,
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
							Name:            constants.OpenVSXServerExtensionPublishJobName,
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
									Value: openvsx.GetOpenVSXServerServiceURL(cheCtx),
								},
								{
									Name:  "OVSX_FORWARDED_HOST",
									Value: cheCtx.CheHost,
								},
								utils.EnvVarFromSecret("OVSX_PAT", credentialsSecret, "openvsx-publisher-token"),
							}, cheCtx.Proxy.AsEnvVars()...),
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
							Command: []string{"/home/openvsx/publish-extensions.sh", "/home/openvsx/extensions/extensions.list"},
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
			Parallelism:             ptr.To(int32(1)),
			BackoffLimit:            ptr.To(int32(3)),
			Completions:             ptr.To(int32(1)),
			TTLSecondsAfterFinished: ptr.To(int32(300)),
			ActiveDeadlineSeconds:   ptr.To(int64(1800)),
		},
	}

	tls.ProvisionMergedCABundle(cheCtx, &job.Spec.Template.Spec, &job.Spec.Template.Spec.Containers[0])

	resources.Pod.EnsureSecurityStandards(
		&job.Spec.Template.Spec,
		constants.DefaultSecurityContextRunAsUser,
		constants.DefaultSecurityContextFsGroup,
	)

	if err := controllerutil.SetControllerReference(cheCtx.CheCluster, job, cheCtx.ClusterAPI.Scheme); err != nil {
		return false, err
	}

	err := cheCtx.ClusterAPI.ClientWrapper.Sync(
		cheCtx.Context,
		job,
		&clientwrapper.SyncOptions{
			DeleteOpts: []client.DeleteOption{client.PropagationPolicy(metav1.DeletePropagationBackground)},
		},
	)
	if errors.IsAlreadyExists(err) {
		return false, nil
	}

	return err == nil, err
}

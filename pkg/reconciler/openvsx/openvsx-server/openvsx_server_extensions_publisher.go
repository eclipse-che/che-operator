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

	"github.com/eclipse-che/che-operator/pkg/common/chelabels"
	"github.com/eclipse-che/che-operator/pkg/common/cheproxy"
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

func (r *OpenVSXServerReconciler) syncExtensionsListConfigMap(cheCtx *chetypes.CheContext) error {
	cm := &corev1.ConfigMap{
		TypeMeta: metav1.TypeMeta{
			Kind:       "ConfigMap",
			APIVersion: "v1",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:      extensionsConfigMapName,
			Namespace: cheCtx.CheCluster.Namespace,
			Labels:    chelabels.GetStandardLabels(serverComponentName),
		},
		Data: map[string]string{
			"extensions.list": "",
		},
	}

	return client.IgnoreAlreadyExists(resources.ConfigMap.Create(cheCtx, cm))
}

func (r *OpenVSXServerReconciler) syncPublishExtensionsJob(cheCtx *chetypes.CheContext) error {
	job, err := r.buildPublishExtensionsJob(cheCtx)
	if err != nil {
		return err
	}

	return resources.Job.Sync(cheCtx, job)
}

func (r *OpenVSXServerReconciler) buildPublishExtensionsJob(cheCtx *chetypes.CheContext) (*batchv1.Job, error) {
	image := defaults.GetOpenVSXImage(cheCtx.CheCluster)
	imagePullPolicy := utils.GetPullPolicyFromDockerImage(image)

	labels := chelabels.GetStandardLabels(extensionsPublisherComponentName)

	env, err := r.collectPublishExtensionsJobEnvVars(cheCtx)
	if err != nil {
		return nil, err
	}

	job := &batchv1.Job{
		TypeMeta: metav1.TypeMeta{
			Kind:       "Job",
			APIVersion: batchv1.SchemeGroupVersion.String(),
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:      extensionsPublisherComponentName,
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
							Name:            extensionsPublisherComponentName,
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
							Command: []string{"/home/openvsx/publish-extensions.sh", "/home/openvsx/extensions/extensions.list"},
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

	return job, nil
}

func (r *OpenVSXServerReconciler) collectPublishExtensionsJobEnvVars(cheCtx *chetypes.CheContext) ([]corev1.EnvVar, error) {
	credentialsSecret := openvsxcommon.GetCredentialsSecretName(cheCtx)

	revision, err := getConfigMapRevision(cheCtx, extensionsConfigMapName)
	if err != nil {
		return nil, err
	}

	env := []corev1.EnvVar{
		{
			Name:  "OVSX_REGISTRY_URL",
			Value: getOpenVSXInternalURL(cheCtx),
		},
		{
			Name:  "OVSX_FORWARDED_HOST",
			Value: cheCtx.CheHost,
		},
		{
			Name:  "EXTENSIONS_REVISION",
			Value: revision,
		},
	}

	env = append(env, cheCtx.Proxy.AsEnvVars()...)
	env = append(env, utils.EnvVarFromSecret("OVSX_PAT", credentialsSecret, "openvsx-publisher-token"))

	return env, nil
}

// getConfigMapRevision returns the resource revision of the given ConfigMap. It is used
// to trigger a redeploy/re-run of the components that consume the ConfigMap content.
func getConfigMapRevision(cheCtx *chetypes.CheContext, name string) (string, error) {
	cm := &corev1.ConfigMap{}
	exists, err := resources.ConfigMap.Get(cheCtx, name, cheCtx.CheCluster.Namespace, cm)
	if !exists {
		return "", err
	}

	return cm.ResourceVersion, nil
}

// getProxyFingerprint returns a stable string for the proxy settings injected into the
// publisher Job, used to detect proxy changes without resyncing the Job.
func getProxyFingerprint(proxy *cheproxy.Proxy) string {
	if proxy == nil {
		return ""
	}

	return fmt.Sprintf("%s|%s|%s", proxy.HttpProxy, proxy.HttpsProxy, proxy.NoProxy)
}

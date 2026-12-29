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

package tls

import (
	"strings"

	"github.com/eclipse-che/che-operator/pkg/common/chetypes"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/utils/ptr"
)

const (
	// TrustedCAVolumeName is the volume name used when mounting ca-certs-merged into Che pods.
	TrustedCAVolumeName = "trusted-ca"
)

// MergedCABundleFile returns the ConfigMap data key / file name for the merged CA bundle.
func MergedCABundleFile() string {
	return kubernetesCABundleCertsFile
}

// MergedCABundleSystemTrustPath is where curl/OpenSSL on RHEL-based images read the system CA bundle.
func MergedCABundleSystemTrustPath() string {
	return kubernetesCABundleCertsDir + "/" + kubernetesCABundleCertsFile
}

// HasMergedCABundle reports whether ca-certs-merged exists and contains a non-empty CA bundle.
func HasMergedCABundle(cheCtx *chetypes.CheContext) bool {
	if cheCtx == nil || cheCtx.CheCluster == nil {
		return false
	}

	cm := &corev1.ConfigMap{}
	exists, err := cheCtx.ClusterAPI.ClientWrapper.GetIgnoreNotFound(
		cheCtx.Context,
		types.NamespacedName{
			Name:      CheMergedCABundleCertsCMName,
			Namespace: cheCtx.CheCluster.Namespace,
		},
		cm,
	)
	if err != nil || !exists {
		return false
	}

	content, ok := cm.Data[kubernetesCABundleCertsFile]
	return ok && strings.TrimSpace(content) != ""
}

// ProvisionMergedCABundle mounts ca-certs-merged into the container at the RHEL system trust
// path and sets SSL_CERT_FILE / CURL_CA_BUNDLE so curl trusts custom/proxy CAs.
// No-op when the merged CA bundle ConfigMap is missing or empty.
func ProvisionMergedCABundle(cheCtx *chetypes.CheContext, podSpec *corev1.PodSpec, container *corev1.Container) {
	if !HasMergedCABundle(cheCtx) || podSpec == nil || container == nil {
		return
	}

	mountPath := MergedCABundleSystemTrustPath()

	if !hasVolume(podSpec.Volumes, TrustedCAVolumeName) {
		podSpec.Volumes = append(podSpec.Volumes, corev1.Volume{
			Name: TrustedCAVolumeName,
			VolumeSource: corev1.VolumeSource{
				ConfigMap: &corev1.ConfigMapVolumeSource{
					LocalObjectReference: corev1.LocalObjectReference{
						Name: CheMergedCABundleCertsCMName,
					},
					Items: []corev1.KeyToPath{
						{
							Key:  kubernetesCABundleCertsFile,
							Path: kubernetesCABundleCertsFile,
						},
					},
					Optional: ptr.To(true),
				},
			},
		})
	}

	if !hasVolumeMount(container.VolumeMounts, TrustedCAVolumeName) {
		container.VolumeMounts = append(container.VolumeMounts, corev1.VolumeMount{
			Name:      TrustedCAVolumeName,
			MountPath: mountPath,
			SubPath:   kubernetesCABundleCertsFile,
			ReadOnly:  true,
		})
	}

	container.Env = setEnvVar(container.Env, "SSL_CERT_FILE", mountPath)
	container.Env = setEnvVar(container.Env, "CURL_CA_BUNDLE", mountPath)
}

func hasVolume(volumes []corev1.Volume, name string) bool {
	for _, v := range volumes {
		if v.Name == name {
			return true
		}
	}
	return false
}

func hasVolumeMount(mounts []corev1.VolumeMount, name string) bool {
	for _, m := range mounts {
		if m.Name == name {
			return true
		}
	}
	return false
}

func setEnvVar(env []corev1.EnvVar, name, value string) []corev1.EnvVar {
	for i := range env {
		if env[i].Name == name {
			env[i].Value = value
			env[i].ValueFrom = nil
			return env
		}
	}
	return append(env, corev1.EnvVar{Name: name, Value: value})
}

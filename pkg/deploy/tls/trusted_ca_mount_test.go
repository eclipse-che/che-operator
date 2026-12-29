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
	"testing"

	chev2 "github.com/eclipse-che/che-operator/api/v2"
	"github.com/eclipse-che/che-operator/pkg/common/infrastructure"
	"github.com/eclipse-che/che-operator/pkg/common/test"
	"github.com/stretchr/testify/assert"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestHasMergedCABundleMissing(t *testing.T) {
	test.StartOn(infrastructure.OpenShiftV4)

	cheCtx := test.NewCheContextBuilder().WithCheCluster(
		&chev2.CheCluster{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "eclipse-che",
				Namespace: "eclipse-che",
			},
		},
	).Build()

	assert.False(t, HasMergedCABundle(cheCtx))
}

func TestHasMergedCABundleEmpty(t *testing.T) {
	test.StartOn(infrastructure.OpenShiftV4)

	cm := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name:      CheMergedCABundleCertsCMName,
			Namespace: "eclipse-che",
		},
		Data: map[string]string{
			MergedCABundleFile(): "   ",
		},
	}
	cheCtx := test.NewCheContextBuilder().WithCheCluster(
		&chev2.CheCluster{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "eclipse-che",
				Namespace: "eclipse-che",
			},
		},
	).WithObjects(cm).Build()

	assert.False(t, HasMergedCABundle(cheCtx))
}

func TestHasMergedCABundlePresent(t *testing.T) {
	test.StartOn(infrastructure.OpenShiftV4)

	cm := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name:      CheMergedCABundleCertsCMName,
			Namespace: "eclipse-che",
		},
		Data: map[string]string{
			MergedCABundleFile(): "-----BEGIN CERTIFICATE-----\nTEST\n-----END CERTIFICATE-----\n",
		},
	}
	cheCtx := test.NewCheContextBuilder().WithCheCluster(
		&chev2.CheCluster{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "eclipse-che",
				Namespace: "eclipse-che",
			},
		},
	).WithObjects(cm).Build()

	assert.True(t, HasMergedCABundle(cheCtx))
}

func TestProvisionMergedCABundle(t *testing.T) {
	test.StartOn(infrastructure.OpenShiftV4)

	cm := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name:      CheMergedCABundleCertsCMName,
			Namespace: "eclipse-che",
		},
		Data: map[string]string{
			MergedCABundleFile(): "-----BEGIN CERTIFICATE-----\nTEST\n-----END CERTIFICATE-----\n",
		},
	}
	cheCtx := test.NewCheContextBuilder().WithCheCluster(
		&chev2.CheCluster{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "eclipse-che",
				Namespace: "eclipse-che",
			},
		},
	).WithObjects(cm).Build()

	podSpec := &corev1.PodSpec{
		Containers: []corev1.Container{{Name: "test"}},
	}
	ProvisionMergedCABundle(cheCtx, podSpec, &podSpec.Containers[0])

	assert.Equal(t, "SSL_CERT_FILE", podSpec.Containers[0].Env[0].Name)
	assert.Equal(t, MergedCABundleSystemTrustPath(), podSpec.Containers[0].Env[0].Value)
	assert.Equal(t, "CURL_CA_BUNDLE", podSpec.Containers[0].Env[1].Name)
	assert.Len(t, podSpec.Volumes, 1)
	assert.Equal(t, TrustedCAVolumeName, podSpec.Volumes[0].Name)
	assert.Len(t, podSpec.Containers[0].VolumeMounts, 1)
	assert.Equal(t, MergedCABundleSystemTrustPath(), podSpec.Containers[0].VolumeMounts[0].MountPath)

	// Idempotent when called again.
	ProvisionMergedCABundle(cheCtx, podSpec, &podSpec.Containers[0])
	assert.Len(t, podSpec.Volumes, 1)
	assert.Len(t, podSpec.Containers[0].VolumeMounts, 1)
	assert.Len(t, podSpec.Containers[0].Env, 2)
}

func TestProvisionMergedCABundleNoOpWhenAbsent(t *testing.T) {
	test.StartOn(infrastructure.OpenShiftV4)

	cheCtx := test.NewCheContextBuilder().WithCheCluster(
		&chev2.CheCluster{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "eclipse-che",
				Namespace: "eclipse-che",
			},
		},
	).Build()

	podSpec := &corev1.PodSpec{
		Containers: []corev1.Container{{Name: "test"}},
	}
	ProvisionMergedCABundle(cheCtx, podSpec, &podSpec.Containers[0])

	assert.Empty(t, podSpec.Volumes)
	assert.Empty(t, podSpec.Containers[0].VolumeMounts)
	assert.Empty(t, podSpec.Containers[0].Env)
}

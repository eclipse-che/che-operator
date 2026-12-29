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
	"strings"
	"testing"

	chev2 "github.com/eclipse-che/che-operator/api/v2"
	"github.com/eclipse-che/che-operator/pkg/common/chetypes"
	"github.com/eclipse-che/che-operator/pkg/common/constants"
	"github.com/eclipse-che/che-operator/pkg/common/infrastructure"
	defaults "github.com/eclipse-che/che-operator/pkg/common/operator-defaults"
	"github.com/eclipse-che/che-operator/pkg/common/test"
	"github.com/eclipse-che/che-operator/pkg/deploy/gateway"
	"github.com/eclipse-che/che-operator/pkg/deploy/openvsx"
	"github.com/eclipse-che/che-operator/pkg/deploy/tls"
	"github.com/stretchr/testify/assert"
	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
)

// reconcileWithReadyDeployment drives the reconciler to completion while simulating the
// parts of the cluster it waits for: the openvsx-server Deployment becoming available and
// the database provision Job completing. Each iteration unblocks one more reconcile stage.
func reconcileWithReadyDeployment(
	reconciler *OpenVSXServerReconciler,
) func(cheCtx *chetypes.CheContext) (reconcile.Result, bool, error) {
	return func(cheCtx *chetypes.CheContext) (reconcile.Result, bool, error) {
		var result reconcile.Result
		var done bool
		var err error

		for i := 0; i < 5; i++ {
			result, done, err = reconciler.Reconcile(cheCtx)
			if done || err != nil {
				break
			}

			markServerDeploymentAvailable(cheCtx)
			markDatabaseProvisionJobComplete(cheCtx)
		}

		return result, done, err
	}
}

func markServerDeploymentAvailable(cheCtx *chetypes.CheContext) {
	key := types.NamespacedName{
		Name:      constants.OpenVSXServerComponentName,
		Namespace: cheCtx.CheCluster.Namespace,
	}

	deployment := &appsv1.Deployment{}
	if exists, _ := cheCtx.ClusterAPI.ClientWrapper.GetIgnoreNotFound(cheCtx.Context, key, deployment); exists {
		deployment.Status.AvailableReplicas = 1
		deployment.Status.UnavailableReplicas = 0
		_ = cheCtx.ClusterAPI.Client.Status().Update(cheCtx.Context, deployment)
	}
}

func markDatabaseProvisionJobComplete(cheCtx *chetypes.CheContext) {
	setDatabaseProvisionJobCondition(cheCtx, batchv1.JobComplete)
}

func markDatabaseProvisionJobFailed(cheCtx *chetypes.CheContext) {
	setDatabaseProvisionJobCondition(cheCtx, batchv1.JobFailed)
}

func setDatabaseProvisionJobCondition(cheCtx *chetypes.CheContext, conditionType batchv1.JobConditionType) {
	job := &batchv1.Job{}
	if exists, _ := cheCtx.ClusterAPI.ClientWrapper.GetIgnoreNotFound(cheCtx.Context, provisionJobKey(cheCtx), job); exists {
		if conditionType == batchv1.JobComplete {
			job.Status.Succeeded = 1
		} else {
			job.Status.Failed = 1
		}

		job.Status.Conditions = []batchv1.JobCondition{
			{
				Type:   conditionType,
				Status: corev1.ConditionTrue,
				Reason: "BackoffLimitExceeded",
			},
		}
		_ = cheCtx.ClusterAPI.Client.Status().Update(cheCtx.Context, job)
	}
}

func provisionJobKey(cheCtx *chetypes.CheContext) types.NamespacedName {
	return types.NamespacedName{
		Name:      constants.OpenVSXDatabaseProvisionJobName,
		Namespace: cheCtx.CheCluster.Namespace,
	}
}

func TestOpenVSXServerReconciler(t *testing.T) {
	test.StartOn(infrastructure.OpenShiftV4)

	cheCtx := test.NewCheContextBuilder().WithCheCluster(
		&chev2.CheCluster{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "eclipse-che",
				Namespace: "eclipse-che",
			},
			Spec: chev2.CheClusterSpec{
				Components: chev2.CheClusterComponents{
					OpenVSXRegistry: chev2.OpenVSXRegistry{
						Enable: ptr.To(true),
					},
				},
			},
		},
	).Build()

	reconciler := NewOpenVSXServerReconciler()
	assert.NoError(t, test.ReconcileTwice(cheCtx, reconcileWithReadyDeployment(reconciler)))

	ns := "eclipse-che"

	key := types.NamespacedName{Name: constants.OpenVSXServerComponentName, Namespace: ns}
	assert.NoError(t, test.ExpectFound(key, &appsv1.Deployment{}))
	assert.NoError(t, test.ExpectFound(key, &corev1.Service{}))
	assert.NoError(t, test.ExpectFound(key, &corev1.PersistentVolumeClaim{}))
	assert.NoError(t, test.ExpectFound(key, &corev1.ConfigMap{}))
	assert.NoError(t, test.ExpectFound(types.NamespacedName{Name: gateway.GatewayConfigMapNamePrefix + constants.OpenVSXServerComponentName, Namespace: ns}, &corev1.ConfigMap{}))
	assert.NoError(t, test.ExpectFound(types.NamespacedName{Name: constants.OpenVSXServerExtensionsConfigMapName, Namespace: ns}, &corev1.ConfigMap{}))
	assert.NoError(t, test.ExpectFound(types.NamespacedName{Name: constants.OpenVSXServerExtensionPublishJobName, Namespace: ns}, &batchv1.Job{}))

	cheCtx.CheCluster.Spec.Components.OpenVSXRegistry.Enable = ptr.To(false)
	assert.NoError(t, test.ReconcileTwice(cheCtx, reconciler.Reconcile))
	assert.NoError(t, test.ExpectNotFound(key, &appsv1.Deployment{}))
	assert.NoError(t, test.ExpectNotFound(key, &corev1.Service{}))
	assert.NoError(t, test.ExpectNotFound(key, &corev1.PersistentVolumeClaim{}))
	assert.NoError(t, test.ExpectNotFound(key, &corev1.ConfigMap{}))
	assert.NoError(t, test.ExpectNotFound(types.NamespacedName{Name: gateway.GatewayConfigMapNamePrefix + constants.OpenVSXServerComponentName, Namespace: ns}, &corev1.ConfigMap{}))
	assert.NoError(t, test.ExpectNotFound(types.NamespacedName{Name: constants.OpenVSXServerExtensionsConfigMapName, Namespace: ns}, &corev1.ConfigMap{}))
	assert.NoError(t, test.ExpectNotFound(types.NamespacedName{Name: constants.OpenVSXServerExtensionPublishJobName, Namespace: ns}, &batchv1.Job{}))
	assert.NoError(t, test.ExpectNotFound(types.NamespacedName{Name: constants.OpenVSXServerExtensionUpdateCronJobName, Namespace: ns}, &batchv1.CronJob{}))
}

func TestPublishJobIncludesProxyEnv(t *testing.T) {
	test.StartOn(infrastructure.OpenShiftV4)

	cheCtx := test.NewCheContextBuilder().WithCheCluster(
		&chev2.CheCluster{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "eclipse-che",
				Namespace: "eclipse-che",
			},
			Spec: chev2.CheClusterSpec{
				Components: chev2.CheClusterComponents{
					OpenVSXRegistry: chev2.OpenVSXRegistry{
						Enable: ptr.To(true),
					},
				},
			},
		},
	).Build()
	cheCtx.Proxy.HttpProxy = "http://proxy.example.com:3128"
	cheCtx.Proxy.HttpsProxy = "http://proxy.example.com:3128"
	cheCtx.Proxy.NoProxy = "localhost,.svc,.cluster.local"

	reconciler := NewOpenVSXServerReconciler()
	assert.NoError(t, test.ReconcileTwice(cheCtx, reconcileWithReadyDeployment(reconciler)))

	job := &batchv1.Job{}
	assert.NoError(t, test.ExpectFound(types.NamespacedName{Name: constants.OpenVSXServerExtensionPublishJobName, Namespace: cheCtx.CheCluster.Namespace}, job))

	container := job.Spec.Template.Spec.Containers[0]
	envMap := make(map[string]string)
	for _, e := range container.Env {
		envMap[e.Name] = e.Value
	}

	assert.Equal(t, cheCtx.Proxy.HttpProxy, envMap["http_proxy"])
	assert.Equal(t, cheCtx.Proxy.HttpsProxy, envMap["https_proxy"])
	assert.Equal(t, cheCtx.Proxy.NoProxy, envMap["no_proxy"])
	assert.Equal(t, cheCtx.Proxy.HttpProxy, envMap["HTTP_PROXY"])
	assert.Equal(t, cheCtx.Proxy.HttpsProxy, envMap["HTTPS_PROXY"])
	assert.Equal(t, cheCtx.Proxy.NoProxy, envMap["NO_PROXY"])
}

func TestPublishJobResyncsOnProxyChange(t *testing.T) {
	test.StartOn(infrastructure.OpenShiftV4)

	cheCtx := test.NewCheContextBuilder().WithCheCluster(
		&chev2.CheCluster{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "eclipse-che",
				Namespace: "eclipse-che",
			},
			Spec: chev2.CheClusterSpec{
				Components: chev2.CheClusterComponents{
					OpenVSXRegistry: chev2.OpenVSXRegistry{
						Enable: ptr.To(true),
					},
				},
			},
		},
	).Build()

	reconciler := NewOpenVSXServerReconciler()
	reconcileReady := reconcileWithReadyDeployment(reconciler)

	assert.NoError(t, test.ReconcileTwice(cheCtx, reconcileReady))

	jobKey := types.NamespacedName{
		Name:      constants.OpenVSXServerExtensionPublishJobName,
		Namespace: cheCtx.CheCluster.Namespace,
	}
	job := &batchv1.Job{}
	assert.NoError(t, test.ExpectFound(jobKey, job))
	assert.Nil(t, findEnvVar(job.Spec.Template.Spec.Containers[0].Env, "HTTP_PROXY"))
	assert.Nil(t, findEnvVar(job.Spec.Template.Spec.Containers[0].Env, "HTTPS_PROXY"))
	assert.Nil(t, findEnvVar(job.Spec.Template.Spec.Containers[0].Env, "NO_PROXY"))

	cheCtx.Proxy.HttpProxy = "http://proxy.example.com:3128"
	cheCtx.Proxy.HttpsProxy = "http://proxy.example.com:3128"
	cheCtx.Proxy.NoProxy = "localhost,.svc,.cluster.local"

	assert.NoError(t, test.ReconcileTwice(cheCtx, reconcileReady))

	job = &batchv1.Job{}
	assert.NoError(t, test.ExpectFound(jobKey, job))

	envMap := make(map[string]string)
	for _, e := range job.Spec.Template.Spec.Containers[0].Env {
		envMap[e.Name] = e.Value
	}
	assert.Equal(t, cheCtx.Proxy.HttpProxy, envMap["HTTP_PROXY"])
	assert.Equal(t, cheCtx.Proxy.HttpsProxy, envMap["HTTPS_PROXY"])
	assert.Equal(t, cheCtx.Proxy.NoProxy, envMap["NO_PROXY"])
}

func TestPublishJobIncludesTrustedCAWhenPresent(t *testing.T) {
	test.StartOn(infrastructure.OpenShiftV4)

	caBundle := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name:      tls.CheMergedCABundleCertsCMName,
			Namespace: "eclipse-che",
		},
		Data: map[string]string{
			tls.MergedCABundleFile(): "-----BEGIN CERTIFICATE-----\nTEST\n-----END CERTIFICATE-----\n",
		},
	}

	cheCtx := test.NewCheContextBuilder().WithCheCluster(
		&chev2.CheCluster{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "eclipse-che",
				Namespace: "eclipse-che",
			},
			Spec: chev2.CheClusterSpec{
				Components: chev2.CheClusterComponents{
					OpenVSXRegistry: chev2.OpenVSXRegistry{
						Enable: ptr.To(true),
					},
				},
			},
		},
	).WithObjects(caBundle).Build()

	reconciler := NewOpenVSXServerReconciler()
	assert.NoError(t, test.ReconcileTwice(cheCtx, reconcileWithReadyDeployment(reconciler)))

	job := &batchv1.Job{}
	assert.NoError(t, test.ExpectFound(types.NamespacedName{
		Name:      constants.OpenVSXServerExtensionPublishJobName,
		Namespace: cheCtx.CheCluster.Namespace,
	}, job))

	assertPublisherTrustedCA(t, &job.Spec.Template.Spec)
}

func TestPublishJobOmitsTrustedCAWhenAbsent(t *testing.T) {
	test.StartOn(infrastructure.OpenShiftV4)

	cheCtx := test.NewCheContextBuilder().WithCheCluster(
		&chev2.CheCluster{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "eclipse-che",
				Namespace: "eclipse-che",
			},
			Spec: chev2.CheClusterSpec{
				Components: chev2.CheClusterComponents{
					OpenVSXRegistry: chev2.OpenVSXRegistry{
						Enable: ptr.To(true),
					},
				},
			},
		},
	).Build()

	reconciler := NewOpenVSXServerReconciler()
	assert.NoError(t, test.ReconcileTwice(cheCtx, reconcileWithReadyDeployment(reconciler)))

	job := &batchv1.Job{}
	assert.NoError(t, test.ExpectFound(types.NamespacedName{
		Name:      constants.OpenVSXServerExtensionPublishJobName,
		Namespace: cheCtx.CheCluster.Namespace,
	}, job))

	assertNoPublisherTrustedCA(t, &job.Spec.Template.Spec)
}

func TestPublishJobResyncsOnTrustedCAChange(t *testing.T) {
	test.StartOn(infrastructure.OpenShiftV4)

	cheCtx := test.NewCheContextBuilder().WithCheCluster(
		&chev2.CheCluster{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "eclipse-che",
				Namespace: "eclipse-che",
			},
			Spec: chev2.CheClusterSpec{
				Components: chev2.CheClusterComponents{
					OpenVSXRegistry: chev2.OpenVSXRegistry{
						Enable: ptr.To(true),
					},
				},
			},
		},
	).Build()

	reconciler := NewOpenVSXServerReconciler()
	reconcileReady := reconcileWithReadyDeployment(reconciler)
	assert.NoError(t, test.ReconcileTwice(cheCtx, reconcileReady))

	jobKey := types.NamespacedName{
		Name:      constants.OpenVSXServerExtensionPublishJobName,
		Namespace: cheCtx.CheCluster.Namespace,
	}
	job := &batchv1.Job{}
	assert.NoError(t, test.ExpectFound(jobKey, job))
	assertNoPublisherTrustedCA(t, &job.Spec.Template.Spec)

	caBundle := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name:      tls.CheMergedCABundleCertsCMName,
			Namespace: cheCtx.CheCluster.Namespace,
		},
		Data: map[string]string{
			tls.MergedCABundleFile(): "-----BEGIN CERTIFICATE-----\nTEST\n-----END CERTIFICATE-----\n",
		},
	}
	assert.NoError(t, cheCtx.ClusterAPI.Client.Create(cheCtx.Context, caBundle))

	assert.NoError(t, test.ReconcileTwice(cheCtx, reconcileReady))

	job = &batchv1.Job{}
	assert.NoError(t, test.ExpectFound(jobKey, job))
	assertPublisherTrustedCA(t, &job.Spec.Template.Spec)
}

func assertPublisherTrustedCA(t *testing.T, podSpec *corev1.PodSpec) {
	t.Helper()

	container := podSpec.Containers[0]
	mountPath := tls.MergedCABundleSystemTrustPath()

	assert.NotNil(t, findEnvVar(container.Env, "SSL_CERT_FILE"))
	assert.Equal(t, mountPath, findEnvVar(container.Env, "SSL_CERT_FILE").Value)
	assert.NotNil(t, findEnvVar(container.Env, "CURL_CA_BUNDLE"))
	assert.Equal(t, mountPath, findEnvVar(container.Env, "CURL_CA_BUNDLE").Value)

	foundVolume := false
	for _, v := range podSpec.Volumes {
		if v.Name == tls.TrustedCAVolumeName {
			foundVolume = true
			if assert.NotNil(t, v.ConfigMap) {
				assert.Equal(t, tls.CheMergedCABundleCertsCMName, v.ConfigMap.Name)
			}
			break
		}
	}
	assert.True(t, foundVolume, "expected trusted-ca volume")

	foundMount := false
	for _, m := range container.VolumeMounts {
		if m.Name == tls.TrustedCAVolumeName {
			foundMount = true
			assert.Equal(t, mountPath, m.MountPath)
			assert.Equal(t, tls.MergedCABundleFile(), m.SubPath)
			assert.True(t, m.ReadOnly)
			break
		}
	}
	assert.True(t, foundMount, "expected trusted-ca volume mount")
}

func assertNoPublisherTrustedCA(t *testing.T, podSpec *corev1.PodSpec) {
	t.Helper()

	container := podSpec.Containers[0]
	assert.Nil(t, findEnvVar(container.Env, "SSL_CERT_FILE"))
	assert.Nil(t, findEnvVar(container.Env, "CURL_CA_BUNDLE"))

	for _, v := range podSpec.Volumes {
		assert.NotEqual(t, tls.TrustedCAVolumeName, v.Name)
	}
	for _, m := range container.VolumeMounts {
		assert.NotEqual(t, tls.TrustedCAVolumeName, m.Name)
	}
}

func TestDeploymentSpecHasWaitDatabaseInitContainer(t *testing.T) {
	test.StartOn(infrastructure.OpenShiftV4)

	cheCtx := test.NewCheContextBuilder().WithCheCluster(
		&chev2.CheCluster{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "eclipse-che",
				Namespace: "eclipse-che",
			},
			Spec: chev2.CheClusterSpec{
				Components: chev2.CheClusterComponents{
					OpenVSXRegistry: chev2.OpenVSXRegistry{
						Enable: ptr.To(true),
					},
				},
			},
		},
	).Build()

	reconciler := NewOpenVSXServerReconciler()
	deployment, err := reconciler.getDeploymentSpec(cheCtx)
	if !assert.NoError(t, err) {
		return
	}

	initContainers := deployment.Spec.Template.Spec.InitContainers
	if !assert.Len(t, initContainers, 1, "expected exactly one init container") {
		return
	}

	ic := initContainers[0]
	assert.Equal(t, "wait-database", ic.Name)
	assert.Equal(t, defaults.GetOpenVSXDatabaseImage(cheCtx.CheCluster), ic.Image)

	expectedSecretName := openvsx.GetCredentialsSecretName(cheCtx)
	envMap := make(map[string]corev1.EnvVar, len(ic.Env))
	for _, e := range ic.Env {
		envMap[e.Name] = e
	}
	assert.Equal(t, constants.OpenVSXDatabaseComponentName, envMap["PGHOST"].Value)
	assert.Equal(t, expectedSecretName, envMap["PGUSER"].ValueFrom.SecretKeyRef.Name)
	assert.Equal(t, expectedSecretName, envMap["PGDATABASE"].ValueFrom.SecretKeyRef.Name)

	if assert.Len(t, ic.Command, 3) {
		assert.Contains(t, ic.Command[2], "pg_isready")
		assert.True(t, strings.Contains(ic.Command[2], "120"), "expected timeout of 120 seconds in the command")
	}

	assert.NotNil(t, ic.Resources.Requests, "init container should have resource requests")
	assert.NotNil(t, ic.Resources.Limits, "init container should have resource limits")
}

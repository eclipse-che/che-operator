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
	defaults "github.com/eclipse-che/che-operator/pkg/common/operator-defaults"
	"github.com/eclipse-che/che-operator/pkg/common/test"
	"github.com/eclipse-che/che-operator/pkg/deploy/gateway"
	"github.com/eclipse-che/che-operator/pkg/deploy/openvsx"
	"github.com/stretchr/testify/assert"
	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
)

// reconcileWithReadyDeployment reconciles once and then simulates the parts of the cluster
// the reconciler waits for: the openvsx-server Deployment becoming available and the
// database provision Job completing. Each pass unblocks one more reconcile stage, so it is
// meant to be driven by test.EnsureReconcile.
func reconcileWithReadyDeployment(
	reconciler *OpenVSXServerReconciler,
) func(cheCtx *chetypes.CheContext) (reconcile.Result, bool, error) {
	return func(cheCtx *chetypes.CheContext) (reconcile.Result, bool, error) {
		result, done, err := reconciler.Reconcile(cheCtx)
		if !done && err == nil {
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
	cheCtx := test.NewCtxBuilder().WithCheCluster(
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
	test.EnsureReconcile(t, cheCtx, reconcileWithReadyDeployment(reconciler))

	ns := "eclipse-che"
	assert.True(t, test.IsObjectExists(cheCtx.ClusterAPI.Client, types.NamespacedName{Name: constants.OpenVSXServerComponentName, Namespace: ns}, &appsv1.Deployment{}))
	assert.True(t, test.IsObjectExists(cheCtx.ClusterAPI.Client, types.NamespacedName{Name: constants.OpenVSXServerComponentName, Namespace: ns}, &corev1.Service{}))
	assert.True(t, test.IsObjectExists(cheCtx.ClusterAPI.Client, types.NamespacedName{Name: constants.OpenVSXServerComponentName, Namespace: ns}, &corev1.PersistentVolumeClaim{}))
	assert.True(t, test.IsObjectExists(cheCtx.ClusterAPI.Client, types.NamespacedName{Name: constants.OpenVSXServerComponentName, Namespace: ns}, &corev1.ConfigMap{}))
	assert.True(t, test.IsObjectExists(cheCtx.ClusterAPI.Client, types.NamespacedName{Name: gateway.GatewayConfigMapNamePrefix + constants.OpenVSXServerComponentName, Namespace: ns}, &corev1.ConfigMap{}))
	assert.True(t, test.IsObjectExists(cheCtx.ClusterAPI.Client, types.NamespacedName{Name: constants.OpenVSXServerExtensionsConfigMapName, Namespace: ns}, &corev1.ConfigMap{}))
	assert.True(t, test.IsObjectExists(cheCtx.ClusterAPI.Client, types.NamespacedName{Name: constants.OpenVSXServerExtensionPublishJobName, Namespace: ns}, &batchv1.Job{}))

	cheCtx.CheCluster.Spec.Components.OpenVSXRegistry.Enable = ptr.To(false)
	test.EnsureReconcile(t, cheCtx, reconciler.Reconcile)

	assert.False(t, test.IsObjectExists(cheCtx.ClusterAPI.Client, types.NamespacedName{Name: constants.OpenVSXServerComponentName, Namespace: ns}, &appsv1.Deployment{}))
	assert.False(t, test.IsObjectExists(cheCtx.ClusterAPI.Client, types.NamespacedName{Name: constants.OpenVSXServerComponentName, Namespace: ns}, &corev1.Service{}))
	assert.False(t, test.IsObjectExists(cheCtx.ClusterAPI.Client, types.NamespacedName{Name: constants.OpenVSXServerComponentName, Namespace: ns}, &corev1.PersistentVolumeClaim{}))
	assert.False(t, test.IsObjectExists(cheCtx.ClusterAPI.Client, types.NamespacedName{Name: constants.OpenVSXServerComponentName, Namespace: ns}, &corev1.ConfigMap{}))
	assert.False(t, test.IsObjectExists(cheCtx.ClusterAPI.Client, types.NamespacedName{Name: gateway.GatewayConfigMapNamePrefix + constants.OpenVSXServerComponentName, Namespace: ns}, &corev1.ConfigMap{}))
	assert.False(t, test.IsObjectExists(cheCtx.ClusterAPI.Client, types.NamespacedName{Name: constants.OpenVSXServerExtensionsConfigMapName, Namespace: ns}, &corev1.ConfigMap{}))
	assert.False(t, test.IsObjectExists(cheCtx.ClusterAPI.Client, types.NamespacedName{Name: constants.OpenVSXServerExtensionPublishJobName, Namespace: ns}, &batchv1.Job{}))
	assert.False(t, test.IsObjectExists(cheCtx.ClusterAPI.Client, types.NamespacedName{Name: constants.OpenVSXServerExtensionUpdateCronJobName, Namespace: ns}, &batchv1.CronJob{}))
}

func TestPublishJobIncludesProxyEnv(t *testing.T) {
	cheCtx := test.NewCtxBuilder().WithCheCluster(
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
	test.EnsureReconcile(t, cheCtx, reconcileWithReadyDeployment(reconciler))

	job := &batchv1.Job{}
	exists, err := cheCtx.ClusterAPI.ClientWrapper.GetIgnoreNotFound(
		cheCtx.Context,
		types.NamespacedName{
			Name:      constants.OpenVSXServerExtensionPublishJobName,
			Namespace: cheCtx.CheCluster.Namespace,
		},
		job,
	)
	if !assert.NoError(t, err) || !assert.True(t, exists, "publisher Job should exist") {
		return
	}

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
	cheCtx := test.NewCtxBuilder().WithCheCluster(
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

	test.EnsureReconcile(t, cheCtx, reconcileReady)

	jobKey := types.NamespacedName{
		Name:      constants.OpenVSXServerExtensionPublishJobName,
		Namespace: cheCtx.CheCluster.Namespace,
	}
	job := &batchv1.Job{}
	exists, err := cheCtx.ClusterAPI.ClientWrapper.GetIgnoreNotFound(cheCtx.Context, jobKey, job)
	if !assert.NoError(t, err) || !assert.True(t, exists, "publisher Job should exist") {
		return
	}
	httpProxyEnv := findEnvVar(job.Spec.Template.Spec.Containers[0].Env, "HTTP_PROXY")
	if assert.NotNil(t, httpProxyEnv) {
		assert.Empty(t, httpProxyEnv.Value)
	}

	cheCtx.Proxy.HttpProxy = "http://proxy.example.com:3128"
	cheCtx.Proxy.HttpsProxy = "http://proxy.example.com:3128"
	cheCtx.Proxy.NoProxy = "localhost,.svc,.cluster.local"

	test.EnsureReconcile(t, cheCtx, reconcileReady)

	job = &batchv1.Job{}
	exists, err = cheCtx.ClusterAPI.ClientWrapper.GetIgnoreNotFound(cheCtx.Context, jobKey, job)
	if !assert.NoError(t, err) || !assert.True(t, exists, "publisher Job should exist after proxy change") {
		return
	}

	envMap := make(map[string]string)
	for _, e := range job.Spec.Template.Spec.Containers[0].Env {
		envMap[e.Name] = e.Value
	}
	assert.Equal(t, cheCtx.Proxy.HttpProxy, envMap["HTTP_PROXY"])
	assert.Equal(t, cheCtx.Proxy.HttpsProxy, envMap["HTTPS_PROXY"])
	assert.Equal(t, cheCtx.Proxy.NoProxy, envMap["NO_PROXY"])
}

func TestDeploymentSpecHasWaitDatabaseInitContainer(t *testing.T) {
	cheCtx := test.NewCtxBuilder().WithCheCluster(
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

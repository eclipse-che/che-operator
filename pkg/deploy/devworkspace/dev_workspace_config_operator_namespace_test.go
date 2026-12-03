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

package devworkspace

import (
	"context"
	"testing"

	controllerv1alpha1 "github.com/devfile/devworkspace-operator/apis/controller/v1alpha1"
	chev2 "github.com/eclipse-che/che-operator/api/v2"
	"github.com/eclipse-che/che-operator/pkg/common/chetypes"
	"github.com/eclipse-che/che-operator/pkg/common/infrastructure"
	"github.com/eclipse-che/che-operator/pkg/common/test"
	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

func TestReconcileDevWorkspaceConfigDualWritesOperatorNamespace(t *testing.T) {
	cheCluster := &chev2.CheCluster{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "eclipse-che",
			Namespace: "eclipse-che",
		},
		Spec: chev2.CheClusterSpec{
			DevEnvironments: chev2.CheClusterDevEnvironments{
				PodSchedulerName: "test-scheduler",
			},
		},
	}
	cheCtx := newDevWorkspaceConfigTestContext(t, cheCluster)

	reconciler := NewDevWorkspaceConfigReconciler()
	ensureDevWorkspaceConfigReconcile(t, cheCtx, reconciler)

	cheDWOC := getDevWorkspaceConfig(t, cheCtx, cheCluster.Namespace)
	operatorDWOC := getDevWorkspaceConfig(t, cheCtx, cheCtx.DWONamespace)

	assert.Empty(t, cmp.Diff(cheDWOC.Config, operatorDWOC.Config))
	assert.Equal(t, "test-scheduler", operatorDWOC.Config.Workspace.SchedulerName)
	assert.NotEmpty(t, cheDWOC.OwnerReferences)
	assert.Empty(t, operatorDWOC.OwnerReferences)
	assert.Equal(t, devWorkspaceOperatorNamespaceLabels(cheCluster.Namespace), operatorDWOC.Labels)

	cheCluster.Spec.DevEnvironments.PodSchedulerName = "updated-scheduler"
	ensureDevWorkspaceConfigReconcile(t, cheCtx, reconciler)

	cheDWOC = getDevWorkspaceConfig(t, cheCtx, cheCluster.Namespace)
	operatorDWOC = getDevWorkspaceConfig(t, cheCtx, cheCtx.DWONamespace)
	assert.Equal(t, "updated-scheduler", cheDWOC.Config.Workspace.SchedulerName)
	assert.Equal(t, "updated-scheduler", operatorDWOC.Config.Workspace.SchedulerName)
}

func TestReconcileDevWorkspaceConfigKeepsOperatorNamespaceCopyInSync(t *testing.T) {
	cheCluster := &chev2.CheCluster{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "eclipse-che",
			Namespace: "eclipse-che",
		},
	}
	existing := &controllerv1alpha1.DevWorkspaceOperatorConfig{
		ObjectMeta: metav1.ObjectMeta{
			Name:        devWorkspaceConfigName,
			Namespace:   "devworkspace-controller",
			Labels:      map[string]string{"custom-label": "value"},
			Annotations: map[string]string{"custom-annotation": "value"},
			Finalizers:  []string{"example.com/finalizer"},
		},
		Config: &controllerv1alpha1.OperatorConfiguration{},
	}
	cheCtx := newDevWorkspaceConfigTestContext(t, cheCluster, existing)
	assert.Equal(t, existing.Namespace, cheCtx.DWONamespace)

	reconciler := NewDevWorkspaceConfigReconciler()
	ensureDevWorkspaceConfigReconcile(t, cheCtx, reconciler)

	operatorDWOC := getDevWorkspaceConfig(t, cheCtx, cheCtx.DWONamespace)
	assert.Equal(t, "value", operatorDWOC.Labels["custom-label"])
	assert.Equal(t, "value", operatorDWOC.Annotations["custom-annotation"])
	assert.Equal(t, []string{"example.com/finalizer"}, operatorDWOC.Finalizers)
	for key, value := range devWorkspaceOperatorNamespaceLabels(cheCluster.Namespace) {
		assert.Equal(t, value, operatorDWOC.Labels[key])
	}

	cheDWOC := getDevWorkspaceConfig(t, cheCtx, cheCluster.Namespace)
	assert.Empty(t, cmp.Diff(cheDWOC.Config, operatorDWOC.Config))

	// An in-sync copy must not be updated again
	ensureDevWorkspaceConfigReconcile(t, cheCtx, reconciler)
	assert.Equal(t, operatorDWOC.ResourceVersion, getDevWorkspaceConfig(t, cheCtx, cheCtx.DWONamespace).ResourceVersion)
}

func TestReconcileDevWorkspaceConfigSkipsDuplicateWhenNamespacesMatch(t *testing.T) {
	cheCluster := &chev2.CheCluster{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "eclipse-che",
			Namespace: "eclipse-che",
		},
	}
	cheCtx := newDevWorkspaceConfigTestContext(t, cheCluster)
	cheCtx.DWONamespace = cheCluster.Namespace

	reconciler := NewDevWorkspaceConfigReconciler()
	ensureDevWorkspaceConfigReconcile(t, cheCtx, reconciler)

	getDevWorkspaceConfig(t, cheCtx, cheCluster.Namespace)

	list := &controllerv1alpha1.DevWorkspaceOperatorConfigList{}
	assert.NoError(t, cheCtx.ClusterAPI.Client.List(context.Background(), list))
	assert.Len(t, list.Items, 1)
	assert.Equal(t, cheCluster.Namespace, list.Items[0].Namespace)
}

func TestReconcileDevWorkspaceConfigRequiresOperatorNamespace(t *testing.T) {
	cheCtx := newDevWorkspaceConfigTestContext(t, nil)
	cheCtx.DWONamespace = ""

	_, done, err := NewDevWorkspaceConfigReconciler().Reconcile(cheCtx)
	assert.Error(t, err)
	assert.False(t, done)

	list := &controllerv1alpha1.DevWorkspaceOperatorConfigList{}
	assert.NoError(t, cheCtx.ClusterAPI.Client.List(context.Background(), list))
	assert.Empty(t, list.Items)
}

func TestFinalizeDevWorkspaceConfigDeletesOperatorNamespaceCopyOnly(t *testing.T) {
	cheCluster := &chev2.CheCluster{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "eclipse-che",
			Namespace: "eclipse-che",
		},
	}
	unrelated := &controllerv1alpha1.DevWorkspaceOperatorConfig{
		ObjectMeta: metav1.ObjectMeta{
			Name:      devWorkspaceConfigName,
			Namespace: "admin-namespace",
		},
		Config: &controllerv1alpha1.OperatorConfiguration{},
	}
	otherChe := &controllerv1alpha1.DevWorkspaceOperatorConfig{
		ObjectMeta: metav1.ObjectMeta{
			Name:      devWorkspaceConfigName,
			Namespace: "other-operator-namespace",
			Labels:    devWorkspaceOperatorNamespaceLabels("other-che"),
		},
		Config: &controllerv1alpha1.OperatorConfiguration{},
	}
	cheCtx := newDevWorkspaceConfigTestContext(t, cheCluster, unrelated, otherChe)

	reconciler := NewDevWorkspaceConfigReconciler()
	ensureDevWorkspaceConfigReconcile(t, cheCtx, reconciler)
	assert.NoError(t, reconciler.Finalize(cheCtx))

	getDevWorkspaceConfig(t, cheCtx, cheCluster.Namespace)
	assertNotFoundDevWorkspaceConfig(t, cheCtx, cheCtx.DWONamespace)
	getDevWorkspaceConfig(t, cheCtx, unrelated.Namespace)
	getDevWorkspaceConfig(t, cheCtx, otherChe.Namespace)
}

func newDevWorkspaceConfigTestContext(
	t *testing.T,
	cheCluster *chev2.CheCluster,
	objects ...*controllerv1alpha1.DevWorkspaceOperatorConfig,
) *chetypes.CheContext {
	t.Helper()
	test.StartOn(infrastructure.OpenShiftV4)
	builder := test.NewCheContextBuilder()
	if cheCluster != nil {
		builder.WithCheCluster(cheCluster)
	}
	for _, object := range objects {
		builder.WithObjects(object)
	}
	return builder.Build()
}

func ensureDevWorkspaceConfigReconcile(
	t *testing.T,
	cheCtx *chetypes.CheContext,
	reconciler *DevWorkspaceConfigReconciler,
) {
	t.Helper()
	_, done, err := reconciler.Reconcile(cheCtx)
	if !assert.NoError(t, err) {
		return
	}
	assert.True(t, done)
}

func getDevWorkspaceConfig(t *testing.T, cheCtx *chetypes.CheContext, namespace string) *controllerv1alpha1.DevWorkspaceOperatorConfig {
	t.Helper()
	dwoc := &controllerv1alpha1.DevWorkspaceOperatorConfig{}
	err := cheCtx.ClusterAPI.Client.Get(context.Background(), types.NamespacedName{
		Name:      devWorkspaceConfigName,
		Namespace: namespace,
	}, dwoc)
	assert.NoError(t, err)
	return dwoc
}

func assertNotFoundDevWorkspaceConfig(t *testing.T, cheCtx *chetypes.CheContext, namespace string) {
	t.Helper()
	dwoc := &controllerv1alpha1.DevWorkspaceOperatorConfig{}
	err := cheCtx.ClusterAPI.Client.Get(context.Background(), types.NamespacedName{
		Name:      devWorkspaceConfigName,
		Namespace: namespace,
	}, dwoc)
	assert.True(t, errors.IsNotFound(err), "expected %s/%s to be gone, got %v", namespace, devWorkspaceConfigName, err)
}

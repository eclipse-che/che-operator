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

package dwoconfig

import (
	"testing"

	controllerv1alpha1 "github.com/devfile/devworkspace-operator/apis/controller/v1alpha1"
	chev2 "github.com/eclipse-che/che-operator/api/v2"
	"github.com/eclipse-che/che-operator/pkg/common/chetypes"
	"github.com/eclipse-che/che-operator/pkg/common/infrastructure"
	"github.com/eclipse-che/che-operator/pkg/common/test"
	"github.com/stretchr/testify/assert"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// existingDWOC builds a DevWorkspaceOperatorConfig that pre-exists in the cluster.
func existingDWOC(config *controllerv1alpha1.OperatorConfiguration) *controllerv1alpha1.DevWorkspaceOperatorConfig {
	return &controllerv1alpha1.DevWorkspaceOperatorConfig{
		ObjectMeta: metav1.ObjectMeta{
			Name:      DevWorkspaceOperatorConfigResourceName,
			Namespace: "eclipse-che",
		},
		TypeMeta: metav1.TypeMeta{
			Kind:       "DevWorkspaceOperatorConfig",
			APIVersion: controllerv1alpha1.GroupVersion.String(),
		},
		Config: config,
	}
}

// reconcileDWOC starts the fake OpenShift cluster, reconciles the DevWorkspaceOperatorConfig
// for the given CheCluster and returns its configuration. The optional mutate function
// allows adjusting the CheContext before reconciliation (e.g. setting proxy values).
func reconcileDWOC(
	t *testing.T,
	cheCluster *chev2.CheCluster,
	mutateCheCtx func(*chetypes.CheContext),
	objects ...client.Object,
) *controllerv1alpha1.OperatorConfiguration {
	t.Helper()

	test.StartOn(infrastructure.OpenShiftV4)

	cheCtx := test.NewCheContextBuilder().WithCheCluster(cheCluster).WithObjects(objects...).Build()

	if mutateCheCtx != nil {
		mutateCheCtx(cheCtx)
	}

	devWorkspaceConfigReconciler := NewReconciler()
	assert.NoError(t, test.ReconcileTwice(cheCtx, devWorkspaceConfigReconciler.Reconcile))

	dwoc := &controllerv1alpha1.DevWorkspaceOperatorConfig{}
	err := cheCtx.ClusterAPI.Client.Get(
		cheCtx.Context,
		types.NamespacedName{Name: DevWorkspaceOperatorConfigResourceName, Namespace: cheCluster.Namespace},
		dwoc)
	assert.NoError(t, err)
	assert.NotNil(t, dwoc.Config)

	return dwoc.Config
}

// reconcileDWOCError starts the fake OpenShift cluster and runs a single reconciliation
// of the DevWorkspaceOperatorConfig for the given CheCluster, returning the produced error.
func reconcileDWOCError(cheCluster *chev2.CheCluster, objects ...client.Object) error {
	test.StartOn(infrastructure.OpenShiftV4)

	cheCtx := test.NewCheContextBuilder().WithCheCluster(cheCluster).WithObjects(objects...).Build()

	_, _, err := NewReconciler().Reconcile(cheCtx)

	return err
}

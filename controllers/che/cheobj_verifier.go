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

package che

import (
	"context"

	"github.com/eclipse-che/che-operator/pkg/common/chelabels"
	"github.com/eclipse-che/che-operator/pkg/common/constants"
	defaults "github.com/eclipse-che/che-operator/pkg/common/operator-defaults"
	"github.com/eclipse-che/che-operator/pkg/deploy/devworkspace"
	"github.com/eclipse-che/che-operator/pkg/provision/resources"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// IsTrustedBundleConfigMap detects whether given config map is the config map with additional CA certificates to be trusted by Che
func IsTrustedBundleConfigMap(ctx context.Context, cl client.Client, obj client.Object) (bool, ctrl.Request) {
	if obj.GetNamespace() == "" {
		// ignore cluster scope objects
		return false, ctrl.Request{}
	}

	checluster, _ := resources.CheCluster.Find(ctx, cl)
	if checluster == nil {
		return false, ctrl.Request{}
	}

	if checluster.Namespace != obj.GetNamespace() {
		// ignore object in another namespace
		return false, ctrl.Request{}
	}

	// Check for component
	if value, exists := obj.GetLabels()[constants.KubernetesComponentLabelKey]; !exists || value != constants.CheCABundle {
		// Labels do not match
		return false, ctrl.Request{}
	}

	// Check for part-of
	if value, exists := obj.GetLabels()[constants.KubernetesPartOfLabelKey]; !exists || value != constants.CheEclipseOrg {
		// ignore not matched labels
		return false, ctrl.Request{}
	}

	return true, ctrl.Request{
		NamespacedName: types.NamespacedName{
			Namespace: checluster.Namespace,
			Name:      checluster.Name,
		},
	}
}

func IsOperatorManaged(ctx context.Context, cl client.Client, obj client.Object) (bool, ctrl.Request) {
	checluster, _ := resources.CheCluster.Find(ctx, cl)
	if checluster == nil {
		return false, ctrl.Request{}
	}

	managedSelector := labels.SelectorFromSet(chelabels.GetOperatorManagedLabels(defaults.GetCheFlavor()))

	// Check whether the object is managed by the operator
	if !managedSelector.Matches(labels.Set(obj.GetLabels())) {
		return false, ctrl.Request{}
	}

	return true, ctrl.Request{
		NamespacedName: types.NamespacedName{
			Namespace: checluster.Namespace,
			Name:      checluster.Name,
		},
	}
}

// IsOperatorManagedClusterObj detects whether the given object is managed by the operator, i.e. labeled with:
// - 'app.kubernetes.io/part-of=che.eclipse.org'
// - 'app.kubernetes.io/managed-by=<flavor>-operator'
// Unlike IsOperatorManaged, the component label is not checked, so it matches the objects of every component.
func IsOperatorManagedClusterObj(obj client.Object) bool {
	objLabels := obj.GetLabels()
	return objLabels[constants.KubernetesPartOfLabelKey] == constants.CheEclipseOrg &&
		objLabels[constants.KubernetesManagedByLabelKey] == defaults.GetOperatorName()
}

// mapOperatorManagedClusterObjToCheCluster maps an operator-managed cluster-scoped object to the CheCluster.
// Cluster-scoped objects cannot be owned by the namespaced CheCluster, so they have to be mapped
// explicitly to trigger a reconcile when they are changed or deleted.
func mapOperatorManagedClusterObjToCheCluster(
	ctx context.Context,
	cl client.Client,
	obj client.Object,
) (bool, ctrl.Request) {
	if !IsOperatorManagedClusterObj(obj) {
		return false, ctrl.Request{}
	}

	checluster, _ := resources.CheCluster.Find(ctx, cl)
	if checluster == nil {
		return false, ctrl.Request{}
	}

	return true, ctrl.Request{
		NamespacedName: types.NamespacedName{
			Namespace: checluster.Namespace,
			Name:      checluster.Name,
		},
	}
}

// IsClusterProxy detects whether given object is the cluster-scoped proxy configuration
// that the operator reads proxy settings from.
func IsClusterProxy(ctx context.Context, cl client.Client, obj client.Object) (bool, ctrl.Request) {
	if obj.GetName() != resources.ProxyResourceName {
		// only the 'cluster' Proxy is relevant, ignore others
		return false, ctrl.Request{}
	}

	checluster, _ := resources.CheCluster.Find(ctx, cl)
	if checluster == nil {
		return false, ctrl.Request{}
	}

	return true, ctrl.Request{
		NamespacedName: types.NamespacedName{
			Namespace: checluster.Namespace,
			Name:      checluster.Name,
		},
	}
}

// isEclipseCheRelatedObj indicates if there is an object in a che namespace with the labels:
// - 'app.kubernetes.io/part-of=che.eclipse.org'
// - 'app.kubernetes.io/instance=che'
func IsEclipseCheRelatedObj(ctx context.Context, cl client.Client, obj client.Object) (bool, ctrl.Request) {
	if obj.GetNamespace() == "" {
		// ignore cluster scope objects
		return false, ctrl.Request{}
	}

	checluster, _ := resources.CheCluster.Find(ctx, cl)
	if checluster == nil {
		return false, ctrl.Request{}
	}

	if checluster.Namespace != obj.GetNamespace() {
		// ignore object in another namespace
		return false, ctrl.Request{}
	}

	// Check for part-of label
	if value, exists := obj.GetLabels()[constants.KubernetesPartOfLabelKey]; !exists || value != constants.CheEclipseOrg {
		return false, ctrl.Request{}
	}

	return true, ctrl.Request{
		NamespacedName: types.NamespacedName{
			Namespace: checluster.Namespace,
			Name:      checluster.Name,
		},
	}
}

// mapDevWorkspaceOperatorPodToCheCluster returns the CheCluster reconcile request if given object
// is a DevWorkspace Operator controller pod.
func mapDevWorkspaceOperatorPodToCheCluster(
	ctx context.Context,
	cl client.Client,
	obj client.Object,
) (bool, ctrl.Request) {
	if !devworkspace.IsDevWorkspaceOperatorPod(obj) {
		return false, ctrl.Request{}
	}

	checluster, _ := resources.CheCluster.Find(ctx, cl)
	if checluster == nil {
		return false, ctrl.Request{}
	}

	return true, ctrl.Request{
		NamespacedName: types.NamespacedName{
			Namespace: checluster.Namespace,
			Name:      checluster.Name,
		},
	}
}

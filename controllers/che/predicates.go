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
	"github.com/eclipse-che/che-operator/pkg/common/dwo"
	"github.com/eclipse-che/che-operator/pkg/common/utils"
	corev1 "k8s.io/api/core/v1"
	configv1 "github.com/openshift/api/config/v1"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
)

// devWorkspaceOperatorPodPredicates lets through only the DevWorkspace Operator controller pod events
// that can change which pod the project clone image is read from.
var devWorkspaceOperatorPodPredicates = predicate.Funcs{
	CreateFunc:  func(e event.CreateEvent) bool { return dwo.IsOperatorPod(e.Object) },
	DeleteFunc:  func(e event.DeleteEvent) bool { return dwo.IsOperatorPod(e.Object) },
	GenericFunc: func(e event.GenericEvent) bool { return dwo.IsOperatorPod(e.Object) },
	UpdateFunc: func(e event.UpdateEvent) bool {
		oldPod, ok := e.ObjectOld.(*corev1.Pod)
		if !ok {
			return false
		}

		newPod, ok := e.ObjectNew.(*corev1.Pod)
		if !ok || !dwo.IsOperatorPod(newPod) {
			return false
		}

		return oldPod.Status.Phase != newPod.Status.Phase ||
			oldPod.DeletionTimestamp.IsZero() != newPod.DeletionTimestamp.IsZero()
	},
}

// operatorManagedClusterObjPredicates lets through only events of objects managed by the operator,
// so that unrelated objects do not trigger a CheCluster lookup.
var operatorManagedClusterObjPredicates = predicate.NewPredicateFuncs(IsOperatorManagedClusterObj)

// clusterIngressConfigPredicates lets through only events of the cluster Ingress config
// (config.openshift.io/v1) in which the domains used to autodetect the workspace base
// domain change. Status-only updates (e.g. status.componentRoutes) are filtered out.
var clusterIngressConfigPredicates = predicate.Funcs{
	UpdateFunc: func(e event.UpdateEvent) bool {
		oldIngress, ok := e.ObjectOld.(*configv1.Ingress)
		if !ok {
			return false
		}

		newIngress, ok := e.ObjectNew.(*configv1.Ingress)
		if !ok {
			return false
		}

		return oldIngress.Spec.Domain != newIngress.Spec.Domain ||
			oldIngress.Spec.AppsDomain != newIngress.Spec.AppsDomain
	},
}

// inNamespaceOrDevWorkspaceOperatorPodEventFilter lets through events of objects in the watched namespace,
// and of the DevWorkspace Operator controller pods, which run in the DevWorkspace Operator namespace.
// It is applied with WithEventFilter, so it filters the events of all watches of the controller.
func inNamespaceOrDevWorkspaceOperatorPodEventFilter(namespace string) predicate.Predicate {
	return predicate.Or(
		utils.InNamespaceEventFilter(namespace),
		predicate.NewPredicateFuncs(dwo.IsOperatorPod),
	)
}

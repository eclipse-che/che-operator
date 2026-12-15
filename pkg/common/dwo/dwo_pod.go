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

package dwo

import (
	"context"
	"fmt"
	"slices"

	"github.com/eclipse-che/che-operator/pkg/common/clusterapi"
	"github.com/eclipse-che/che-operator/pkg/common/constants"
	"github.com/eclipse-che/che-operator/pkg/common/utils"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func GetPods(context context.Context, namespace string) ([]*corev1.Pod, error) {
	cw := clusterapi.Get().ClientWrapper

	opts := &client.ListOptions{
		LabelSelector: labels.SelectorFromSet(GetOperatorLabels()),
		Namespace:     namespace,
	}
	items, err := cw.List(context, &corev1.PodList{}, opts)
	if err != nil {
		return nil, fmt.Errorf("failed to list DevWorkspace operator pods: %w", err)
	}

	pods := slices.DeleteFunc(items,
		func(item runtime.Object) bool {
			pod, ok := item.(*corev1.Pod)
			return !ok || pod.Spec.ServiceAccountName != constants.DWOServiceAccountName
		},
	)

	return utils.Map(pods,
		func(obj runtime.Object) *corev1.Pod {
			return obj.(*corev1.Pod)
		},
	), nil
}

// IsOperatorPod returns true if the object is a DevWorkspace Operator controller pod.
func IsOperatorPod(obj client.Object) bool {
	pod, ok := obj.(*corev1.Pod)

	return ok &&
		utils.ContainsEntries(obj.GetLabels(), GetOperatorLabels()) &&
		pod.Spec.ServiceAccountName == constants.DWOServiceAccountName
}

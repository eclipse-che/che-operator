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

	"github.com/eclipse-che/che-operator/pkg/common/constants"
	"github.com/eclipse-che/che-operator/pkg/common/utils"
	"github.com/eclipse-che/che-operator/pkg/provision/clientwrapper"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/labels"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// GetOperatorPods lists DevWorkspace Operator controller Pods in the given namespace
// (all namespaces if empty), matched by labels and ServiceAccount.
func GetOperatorPods(
	ctx context.Context,
	clientWrapper clientwrapper.ClientWrapper,
	namespace string,
) ([]*corev1.Pod, error) {
	items, err := clientWrapper.List(
		ctx,
		&corev1.PodList{},
		&client.ListOptions{
			LabelSelector: labels.SelectorFromSet(GetOperatorLabels()),
			Namespace:     namespace,
		},
	)
	if err != nil {
		return nil, fmt.Errorf("failed to list DevWorkspace Operator Pods in namespace %q: %w", namespace, err)
	}

	var pods []*corev1.Pod

	for _, item := range items {
		pod, ok := item.(*corev1.Pod)
		if ok && pod.Spec.ServiceAccountName == constants.DWOServiceAccountName {
			pods = append(pods, pod)
		}
	}

	return pods, nil
}

// IsOperatorPod returns true if the object is a DevWorkspace Operator controller pod.
func IsOperatorPod(obj client.Object) bool {
	pod, ok := obj.(*corev1.Pod)

	return ok &&
		utils.ContainsEntries(obj.GetLabels(), GetOperatorLabels()) &&
		pod.Spec.ServiceAccountName == constants.DWOServiceAccountName
}

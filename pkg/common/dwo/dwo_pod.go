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
	"slices"

	"github.com/eclipse-che/che-operator/pkg/common/chetypes"
	"github.com/eclipse-che/che-operator/pkg/common/constants"
	"github.com/eclipse-che/che-operator/pkg/common/utils"
	"github.com/eclipse-che/che-operator/pkg/provision/resources"
	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func GetPods(cheCtx *chetypes.CheContext, namespace string) ([]corev1.Pod, error) {
	pods, err := resources.Pod.List(cheCtx, namespace, GetOperatorLabels())
	if err != nil {
		return nil, err
	}

	return slices.DeleteFunc(pods,
		func(pod corev1.Pod) bool {
			return pod.Spec.ServiceAccountName != constants.DWOServiceAccountName
		}), nil
}

// IsOperatorPod returns true if the object is a DevWorkspace Operator controller pod.
func IsOperatorPod(obj client.Object) bool {
	pod, ok := obj.(*corev1.Pod)

	return ok &&
		utils.ContainsEntries(obj.GetLabels(), GetOperatorLabels()) &&
		pod.Spec.ServiceAccountName == constants.DWOServiceAccountName
}

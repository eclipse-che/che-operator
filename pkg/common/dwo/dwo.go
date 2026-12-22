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
	"errors"
	"fmt"

	"github.com/eclipse-che/che-operator/pkg/common/chetypes"
	"github.com/eclipse-che/che-operator/pkg/common/constants"
	"github.com/eclipse-che/che-operator/pkg/provision/clientwrapper"
	corev1 "k8s.io/api/core/v1"
)

// ErrMultipleOperatorNamespaces is returned when DevWorkspace Operator Pods are found
// running in more than one namespace, which indicates an invalid deployment.
var ErrMultipleOperatorNamespaces = errors.New("multiple DevWorkspace Operator Pods were found across different namespaces")

func GetOperatorLabels() map[string]string {
	return map[string]string{
		constants.KubernetesNameLabelKey:   constants.DWOKubernetesNameLabelValue,
		constants.KubernetesPartOfLabelKey: constants.DWOKubernetesPartOfLabelValue,
	}
}

func GetOperatorNamespace(ctx context.Context, clientWrapper clientwrapper.ClientWrapper) (string, error) {
	pods, err := GetOperatorPods(ctx, clientWrapper, "")
	if err != nil {
		return "", err
	}

	namespace := ""

	for _, pod := range pods {
		if namespace != "" && namespace != pod.Namespace {
			return "", fmt.Errorf("%w: %s, %s", ErrMultipleOperatorNamespaces, namespace, pod.Namespace)
		}
		namespace = pod.Namespace
	}

	return namespace, nil
}

// GetProjectCloneImage returns the image of the project clone init container that the
// DevWorkspace Operator adds to workspace pods. Unless overridden in the CheCluster, the image
// is read from the running DevWorkspace Operator. Returns an empty string if it is not found.
func GetProjectCloneImage(cheCtx *chetypes.CheContext) (string, error) {
	projectCloneContainer := cheCtx.CheCluster.Spec.DevEnvironments.ProjectCloneContainer
	if projectCloneContainer != nil && projectCloneContainer.Image != "" {
		return projectCloneContainer.Image, nil
	}

	if cheCtx.DWONamespace == "" {
		return "", nil
	}

	pods, err := GetOperatorPods(cheCtx.Context, cheCtx.ClusterAPI.ClientWrapper, cheCtx.DWONamespace)
	if err != nil {
		return "", err
	}

	// During a rolling update old and new pods coexist, so the newest active pod is used.
	var newestPod *corev1.Pod

	for _, pod := range pods {
		if pod.DeletionTimestamp != nil || pod.Status.Phase == corev1.PodSucceeded || pod.Status.Phase == corev1.PodFailed {
			continue
		}

		if newestPod == nil || newestPod.CreationTimestamp.Before(&pod.CreationTimestamp) {
			newestPod = pod
		}
	}

	if newestPod == nil {
		return "", nil
	}

	for _, container := range newestPod.Spec.Containers {
		for _, env := range container.Env {
			if env.Name == constants.DWOProjectCloneImageEnvName && env.Value != "" {
				return env.Value, nil
			}
		}
	}

	return "", nil
}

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
	"testing"

	"github.com/eclipse-che/che-operator/pkg/common/infrastructure"
	"github.com/eclipse-che/che-operator/pkg/common/test"
	"github.com/stretchr/testify/assert"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func TestGetPods(t *testing.T) {
	type testCase struct {
		name         string
		namespace    string
		initObjects  []client.Object
		expectedPods []string
	}

	newDWOPod := func(name string, namespace string) *corev1.Pod {
		pod := test.NewDWOPod(namespace, "project-clone:dwo")
		pod.Name = name
		return pod
	}

	testCases := []testCase{
		{
			name:         "Single DevWorkspace Operator pod in namespace",
			namespace:    "devworkspace-controller",
			initObjects:  []client.Object{newDWOPod("dwo-a", "devworkspace-controller")},
			expectedPods: []string{"devworkspace-controller/dwo-a"},
		},
		{
			name:      "All namespaces when namespace is empty",
			namespace: "",
			initObjects: []client.Object{
				newDWOPod("dwo-a", "devworkspace-controller"),
				newDWOPod("dwo-b", "other-namespace"),
			},
			expectedPods: []string{"devworkspace-controller/dwo-a", "other-namespace/dwo-b"},
		},
		{
			name:      "Pod in another namespace is excluded",
			namespace: "devworkspace-controller",
			initObjects: []client.Object{
				newDWOPod("dwo-a", "devworkspace-controller"),
				newDWOPod("dwo-b", "other-namespace"),
			},
			expectedPods: []string{"devworkspace-controller/dwo-a"},
		},
		{
			name:      "Pod with another service account is skipped",
			namespace: "devworkspace-controller",
			initObjects: []client.Object{
				newDWOPod("dwo-a", "devworkspace-controller"),
				otherServiceAccountPod(newDWOPod("dwo-other-sa", "devworkspace-controller")),
			},
			expectedPods: []string{"devworkspace-controller/dwo-a"},
		},
		{
			name:      "Pod without DevWorkspace Operator labels is not returned",
			namespace: "devworkspace-controller",
			initObjects: []client.Object{
				podWithoutOperatorLabels(newDWOPod("dwo-no-labels", "devworkspace-controller")),
			},
			expectedPods: nil,
		},
		{
			name:      "Webhook server pod is not returned",
			namespace: "devworkspace-controller",
			initObjects: []client.Object{
				webhookServerPod(newDWOPod("dwo-webhook", "devworkspace-controller")),
			},
			expectedPods: nil,
		},
		{
			name:         "No DevWorkspace Operator pods",
			namespace:    "devworkspace-controller",
			expectedPods: nil,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			test.StartOn(infrastructure.OpenShiftV4)

			cheCtx := test.NewCheContextBuilder().WithObjects(testCase.initObjects...).Build()

			pods, err := GetOperatorPods(cheCtx.Context, cheCtx.ClusterAPI.ClientWrapper, testCase.namespace)
			assert.NoError(t, err)

			podNames := make([]string, 0, len(pods))

			for _, pod := range pods {
				podNames = append(podNames, pod.Namespace+"/"+pod.Name)
			}

			assert.ElementsMatch(t, testCase.expectedPods, podNames)
		})
	}
}

func TestIsDevWorkspaceOperatorPod(t *testing.T) {
	dwoPod := test.NewDWOPod("devworkspace-controller", "project-clone:dwo")

	type testCase struct {
		name     string
		obj      client.Object
		expected bool
	}

	testCases := []testCase{
		{name: "DevWorkspace Operator controller pod", obj: dwoPod.DeepCopy(), expected: true},
		{name: "Pod with another service account", obj: otherServiceAccountPod(dwoPod.DeepCopy()), expected: false},
		{name: "DevWorkspace Operator webhook server pod", obj: webhookServerPod(dwoPod.DeepCopy()), expected: false},
		{
			name:     "ConfigMap with DevWorkspace Operator controller labels",
			obj:      &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Labels: dwoPod.Labels}},
			expected: false,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			assert.Equal(t, testCase.expected, IsOperatorPod(testCase.obj))
		})
	}
}

func otherServiceAccountPod(pod *corev1.Pod) *corev1.Pod {
	pod.Spec.ServiceAccountName = "default"
	return pod
}

func podWithoutOperatorLabels(pod *corev1.Pod) *corev1.Pod {
	pod.Labels = map[string]string{}
	return pod
}

func webhookServerPod(pod *corev1.Pod) *corev1.Pod {
	pod.Labels["app.kubernetes.io/name"] = "devworkspace-webhook-server"
	return pod
}

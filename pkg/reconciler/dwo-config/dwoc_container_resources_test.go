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

	v1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	controllerv1alpha1 "github.com/devfile/devworkspace-operator/apis/controller/v1alpha1"
	chev2 "github.com/eclipse-che/che-operator/api/v2"
	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
)

// quantityComparer compares resource.Quantity values instead of their internal
// representation: the DevWorkspaceOperatorConfig sync round-trip canonicalizes
// quantities (e.g. "2000m" becomes "2"), which must not make equal values fail.
var quantityComparer = cmp.Comparer(func(a, b resource.Quantity) bool {
	return a.Equal(b)
})

func TestReconcileDevWorkspaceConfigDefaultContainerResources(t *testing.T) {
	newDefaultContainerResources := func() *corev1.ResourceRequirements {
		return &corev1.ResourceRequirements{
			Limits: corev1.ResourceList{
				corev1.ResourceMemory: resource.MustParse("128Mi"),
			},
			Requests: corev1.ResourceList{
				corev1.ResourceMemory: resource.MustParse("64Mi"),
			},
		}
	}

	type testCase struct {
		name                       string
		devEnvironments            chev2.CheClusterDevEnvironments
		expectedContainerResources *corev1.ResourceRequirements
	}

	testCases := []testCase{
		{
			name: "Create DevWorkspaceOperatorConfig with non empty default container resources",
			devEnvironments: chev2.CheClusterDevEnvironments{
				DisableContainerBuildCapabilities: new(true),
				DefaultContainerResources:         newDefaultContainerResources(),
			},
			expectedContainerResources: newDefaultContainerResources(),
		},
		{
			name: "Create DevWorkspaceOperatorConfig with nil default container resources",
			devEnvironments: chev2.CheClusterDevEnvironments{
				DisableContainerBuildCapabilities: new(true),
				DefaultContainerResources:         nil,
			},
			expectedContainerResources: nil,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			config := reconcileDWOC(t, &chev2.CheCluster{
				ObjectMeta: v1.ObjectMeta{
					Name:      "eclipse-che",
					Namespace: "eclipse-che",
				},
				Spec: chev2.CheClusterSpec{DevEnvironments: testCase.devEnvironments},
			}, nil)

			assert.Empty(t, cmp.Diff(testCase.expectedContainerResources,
				config.Workspace.DefaultContainerResources, quantityComparer))
		})
	}
}

func TestReconcileDevWorkspaceConfigContainerResourceCaps(t *testing.T) {
	// The values are built with functions so that each usage gets a fresh instance:
	// the fake client normalizes quantities during reconciliation (e.g. "2000m" becomes "2"),
	// which must not leak into the expected values of subsequent test cases.
	newContainerResourceCaps := func() *corev1.ResourceRequirements {
		return &corev1.ResourceRequirements{
			Limits: corev1.ResourceList{
				corev1.ResourceMemory: resource.MustParse("2Gi"),
				corev1.ResourceCPU:    resource.MustParse("2000m"),
			},
			Requests: corev1.ResourceList{
				corev1.ResourceMemory: resource.MustParse("1Gi"),
				corev1.ResourceCPU:    resource.MustParse("1000m"),
			},
		}
	}

	newUpdatedContainerResourceCaps := func() *corev1.ResourceRequirements {
		return &corev1.ResourceRequirements{
			Limits: corev1.ResourceList{
				corev1.ResourceMemory: resource.MustParse("4Gi"),
				corev1.ResourceCPU:    resource.MustParse("4000m"),
			},
			Requests: corev1.ResourceList{
				corev1.ResourceMemory: resource.MustParse("2Gi"),
				corev1.ResourceCPU:    resource.MustParse("2000m"),
			},
		}
	}

	type testCase struct {
		name                  string
		devEnvironments       chev2.CheClusterDevEnvironments
		existedObjects        []client.Object
		expectedContainerCaps *corev1.ResourceRequirements
	}

	testCases := []testCase{
		{
			name: "Create DevWorkspaceOperatorConfig with non empty container resource caps",
			devEnvironments: chev2.CheClusterDevEnvironments{
				DisableContainerBuildCapabilities: new(true),
				ContainerResourceCaps:             newContainerResourceCaps(),
			},
			expectedContainerCaps: newContainerResourceCaps(),
		},
		{
			name: "Create DevWorkspaceOperatorConfig with nil container resource caps",
			devEnvironments: chev2.CheClusterDevEnvironments{
				DisableContainerBuildCapabilities: new(true),
				ContainerResourceCaps:             nil,
			},
			expectedContainerCaps: nil,
		},
		{
			name: "Update existing DevWorkspaceOperatorConfig by adding container resource caps",
			devEnvironments: chev2.CheClusterDevEnvironments{
				DisableContainerBuildCapabilities: new(true),
				ContainerResourceCaps:             newContainerResourceCaps(),
			},
			existedObjects: []client.Object{
				existingDWOC(&controllerv1alpha1.OperatorConfiguration{
					Workspace: &controllerv1alpha1.WorkspaceConfig{
						ContainerResourceCaps: nil,
					},
				}),
			},
			expectedContainerCaps: newContainerResourceCaps(),
		},
		{
			name: "Update existing DevWorkspaceOperatorConfig by changing container resource caps",
			devEnvironments: chev2.CheClusterDevEnvironments{
				DisableContainerBuildCapabilities: new(true),
				ContainerResourceCaps:             newUpdatedContainerResourceCaps(),
			},
			existedObjects: []client.Object{
				existingDWOC(&controllerv1alpha1.OperatorConfiguration{
					Workspace: &controllerv1alpha1.WorkspaceConfig{
						ContainerResourceCaps: newContainerResourceCaps(),
					},
				}),
			},
			expectedContainerCaps: newUpdatedContainerResourceCaps(),
		},
		{
			name: "Update existing DevWorkspaceOperatorConfig by removing container resource caps",
			devEnvironments: chev2.CheClusterDevEnvironments{
				DisableContainerBuildCapabilities: new(true),
				ContainerResourceCaps:             nil,
			},
			existedObjects: []client.Object{
				existingDWOC(&controllerv1alpha1.OperatorConfiguration{
					Workspace: &controllerv1alpha1.WorkspaceConfig{
						ContainerResourceCaps: newContainerResourceCaps(),
					},
				}),
			},
			expectedContainerCaps: nil,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			config := reconcileDWOC(t, &chev2.CheCluster{
				ObjectMeta: v1.ObjectMeta{
					Name:      "eclipse-che",
					Namespace: "eclipse-che",
				},
				Spec: chev2.CheClusterSpec{DevEnvironments: testCase.devEnvironments},
			}, nil, testCase.existedObjects...)

			assert.Empty(t, cmp.Diff(testCase.expectedContainerCaps,
				config.Workspace.ContainerResourceCaps, quantityComparer))
		})
	}
}

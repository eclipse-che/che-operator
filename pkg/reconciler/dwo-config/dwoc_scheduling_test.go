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
	"github.com/stretchr/testify/assert"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func TestReconcileDevWorkspaceConfigScheduling(t *testing.T) {
	podAffinity := &corev1.PodAffinity{
		RequiredDuringSchedulingIgnoredDuringExecution: []corev1.PodAffinityTerm{
			{
				LabelSelector: &metav1.LabelSelector{
					MatchLabels: map[string]string{"app": "test"},
				},
				TopologyKey: "kubernetes.io/hostname",
			},
		},
	}

	podAntiAffinity := &corev1.PodAntiAffinity{
		PreferredDuringSchedulingIgnoredDuringExecution: []corev1.WeightedPodAffinityTerm{
			{
				Weight: 100,
				PodAffinityTerm: corev1.PodAffinityTerm{
					LabelSelector: &metav1.LabelSelector{
						MatchLabels: map[string]string{"app": "test"},
					},
					TopologyKey: "topology.kubernetes.io/zone",
				},
			},
		},
	}

	topologySpreadConstraints := []corev1.TopologySpreadConstraint{
		{
			MaxSkew:           1,
			TopologyKey:       "topology.kubernetes.io/zone",
			WhenUnsatisfiable: corev1.ScheduleAnyway,
			LabelSelector: &metav1.LabelSelector{
				MatchLabels: map[string]string{"app": "test"},
			},
		},
	}

	expectedOperatorConfig := &controllerv1alpha1.OperatorConfiguration{
		Workspace: &controllerv1alpha1.WorkspaceConfig{
			PodAffinity:               podAffinity,
			PodAntiAffinity:           podAntiAffinity,
			TopologySpreadConstraints: topologySpreadConstraints,
		},
	}

	type testCase struct {
		name                   string
		devEnvironments        chev2.CheClusterDevEnvironments
		existedObjects         []client.Object
		expectedOperatorConfig *controllerv1alpha1.OperatorConfiguration
	}

	testCases := []testCase{
		{
			name: "Create DevWorkspaceOperatorConfig with scheduling configuration",
			devEnvironments: chev2.CheClusterDevEnvironments{
				PodAffinity:               podAffinity,
				PodAntiAffinity:           podAntiAffinity,
				TopologySpreadConstraints: topologySpreadConstraints,
			},
			expectedOperatorConfig: expectedOperatorConfig,
		},
		{
			name: "Update existing DevWorkspaceOperatorConfig by overwriting scheduling configuration",
			devEnvironments: chev2.CheClusterDevEnvironments{
				PodAffinity:               podAffinity,
				PodAntiAffinity:           podAntiAffinity,
				TopologySpreadConstraints: topologySpreadConstraints,
			},
			existedObjects: []client.Object{
				existingDWOC(&controllerv1alpha1.OperatorConfiguration{
					Workspace: &controllerv1alpha1.WorkspaceConfig{
						PodAffinity: &corev1.PodAffinity{},
						PodAntiAffinity: &corev1.PodAntiAffinity{
							RequiredDuringSchedulingIgnoredDuringExecution: []corev1.PodAffinityTerm{
								{
									TopologyKey: "kubernetes.io/hostname",
								},
							},
						},
						TopologySpreadConstraints: []corev1.TopologySpreadConstraint{
							{
								MaxSkew:     2,
								TopologyKey: "kubernetes.io/hostname",
							},
						},
					},
				}),
			},
			expectedOperatorConfig: expectedOperatorConfig,
		},
		{
			name:            "Update existing DevWorkspaceOperatorConfig by removing scheduling configuration",
			devEnvironments: chev2.CheClusterDevEnvironments{},
			existedObjects: []client.Object{
				existingDWOC(&controllerv1alpha1.OperatorConfiguration{
					Workspace: &controllerv1alpha1.WorkspaceConfig{
						PodAffinity:               podAffinity,
						PodAntiAffinity:           podAntiAffinity,
						TopologySpreadConstraints: topologySpreadConstraints,
					},
				}),
			},
			expectedOperatorConfig: &controllerv1alpha1.OperatorConfiguration{
				Workspace: &controllerv1alpha1.WorkspaceConfig{},
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			config := reconcileDWOC(t, &chev2.CheCluster{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "eclipse-che",
					Namespace: "eclipse-che",
				},
				Spec: chev2.CheClusterSpec{DevEnvironments: testCase.devEnvironments},
			}, nil, testCase.existedObjects...)

			expectedWorkspace := testCase.expectedOperatorConfig.Workspace
			assert.Equal(t, expectedWorkspace.PodAffinity, config.Workspace.PodAffinity)
			assert.Equal(t, expectedWorkspace.PodAntiAffinity, config.Workspace.PodAntiAffinity)
			assert.Equal(t, expectedWorkspace.TopologySpreadConstraints, config.Workspace.TopologySpreadConstraints)
		})
	}
}

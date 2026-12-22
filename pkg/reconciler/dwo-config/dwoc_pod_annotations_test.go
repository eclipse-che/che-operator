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
	"github.com/stretchr/testify/assert"
)

func TestReconcileDevWorkspaceAnnotations(t *testing.T) {
	type testCase struct {
		name                   string
		devEnvironments        chev2.CheClusterDevEnvironments
		existedObjects         []client.Object
		expectedPodAnnotations map[string]string
	}

	testCases := []testCase{
		{
			name: "Set specific annotations",
			devEnvironments: chev2.CheClusterDevEnvironments{
				WorkspacesPodAnnotations: map[string]string{
					"key1": "value1",
					"key2": "value2",
				},
			},
			expectedPodAnnotations: map[string]string{
				"key1": "value1",
				"key2": "value2",
			},
		},
		{
			name: "Remove annotations",
			devEnvironments: chev2.CheClusterDevEnvironments{
				WorkspacesPodAnnotations: nil,
			},
			expectedPodAnnotations: nil,
			existedObjects: []client.Object{
				existingDWOC(&controllerv1alpha1.OperatorConfiguration{
					Workspace: &controllerv1alpha1.WorkspaceConfig{
						PodAnnotations: map[string]string{
							"key1": "value1",
							"key2": "value2",
						},
					},
				}),
			},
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

			assert.Equal(t, testCase.expectedPodAnnotations, config.Workspace.PodAnnotations)
		})
	}
}

func TestReconcileDevWorkspaceIgnoredUnrecoverableEvents(t *testing.T) {
	type testCase struct {
		name                               string
		devEnvironments                    chev2.CheClusterDevEnvironments
		existedObjects                     []client.Object
		expectedIgnoredUnrecoverableEvents []string
	}

	testCases := []testCase{
		{
			name: "Set events",
			devEnvironments: chev2.CheClusterDevEnvironments{
				IgnoredUnrecoverableEvents: []string{
					"value1",
					"value2",
				},
			},
			expectedIgnoredUnrecoverableEvents: []string{
				"value1",
				"value2",
			},
		},
		{
			name:                               "Empty events slice keeps field nil",
			devEnvironments:                    chev2.CheClusterDevEnvironments{IgnoredUnrecoverableEvents: []string{}},
			expectedIgnoredUnrecoverableEvents: nil,
		},
		{
			name:                               "Remove events",
			devEnvironments:                    chev2.CheClusterDevEnvironments{IgnoredUnrecoverableEvents: nil},
			expectedIgnoredUnrecoverableEvents: nil,
			existedObjects: []client.Object{
				existingDWOC(&controllerv1alpha1.OperatorConfiguration{
					Workspace: &controllerv1alpha1.WorkspaceConfig{
						IgnoredUnrecoverableEvents: []string{
							"value1",
							"value2",
						},
					},
				}),
			},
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

			assert.Equal(t, testCase.expectedIgnoredUnrecoverableEvents, config.Workspace.IgnoredUnrecoverableEvents)
		})
	}
}

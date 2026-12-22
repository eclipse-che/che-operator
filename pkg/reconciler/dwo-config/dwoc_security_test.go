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
	"fmt"
	"sort"
	"testing"

	v1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	controllerv1alpha1 "github.com/devfile/devworkspace-operator/apis/controller/v1alpha1"
	chev2 "github.com/eclipse-che/che-operator/api/v2"
	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"github.com/stretchr/testify/assert"
	corev1 "k8s.io/api/core/v1"
)

func TestReconcileDevWorkspaceConfigForContainerCapabilities(t *testing.T) {
	var unmasked = corev1.UnmaskedProcMount

	type testCase struct {
		name                   string
		devEnvironments        chev2.CheClusterDevEnvironments
		existedObjects         []client.Object
		expectedOperatorConfig *controllerv1alpha1.OperatorConfiguration
	}

	testCases := []testCase{
		{
			name: "Create DevWorkspaceOperatorConfig without Container Security Context if all capabilities disabled",
			devEnvironments: chev2.CheClusterDevEnvironments{
				DisableContainerBuildCapabilities: new(true),
				DisableContainerRunCapabilities:   new(true),
			},
			expectedOperatorConfig: &controllerv1alpha1.OperatorConfiguration{
				Workspace: &controllerv1alpha1.WorkspaceConfig{},
			},
		},
		{
			name: "Create DevWorkspaceOperatorConfig with Container Security Context if container build enabled",
			devEnvironments: chev2.CheClusterDevEnvironments{
				DisableContainerBuildCapabilities: new(false),
				DisableContainerRunCapabilities:   new(true),
			},
			expectedOperatorConfig: &controllerv1alpha1.OperatorConfiguration{
				Workspace: &controllerv1alpha1.WorkspaceConfig{
					ContainerSecurityContext: defaultBuildCapabilitiesSecurityContext(),
				},
			},
		},
		{
			name: "Create DevWorkspaceOperatorConfig with Container Security Context if container run enabled",
			devEnvironments: chev2.CheClusterDevEnvironments{
				WorkspacesPodAnnotations: map[string]string{
					"annotation_1": "value_1",
					"annotation_2": "value_1",
				},
				DisableContainerBuildCapabilities: new(true),
				DisableContainerRunCapabilities:   new(false),
				ContainerRunConfiguration: &chev2.ContainerRunConfiguration{
					OpenShiftSecurityContextConstraint: "container-run",
					WorkspacesPodAnnotations: map[string]string{
						"annotation_1": "value_2",
						"annotation_3": "value_2",
					},
					ContainerSecurityContext: &corev1.SecurityContext{
						ProcMount: &unmasked,
						Capabilities: &corev1.Capabilities{
							Add: []corev1.Capability{"SETUID", "SETGID"},
						},
					},
				},
			},
			expectedOperatorConfig: &controllerv1alpha1.OperatorConfiguration{
				Workspace: &controllerv1alpha1.WorkspaceConfig{
					HostUsers: new(false),
					PodAnnotations: map[string]string{
						"annotation_1": "value_2",
						"annotation_2": "value_1",
						"annotation_3": "value_2",
					},
					ContainerSecurityContext: &corev1.SecurityContext{
						ProcMount: &unmasked,
						Capabilities: &corev1.Capabilities{
							Add: []corev1.Capability{"SETUID", "SETGID"},
						},
					},
				},
			},
		},
		{
			name: "Update existing DevWorkspaceOperatorConfig by adding Container Security Context",
			devEnvironments: chev2.CheClusterDevEnvironments{
				DisableContainerBuildCapabilities: new(false),
				DisableContainerRunCapabilities:   new(true),
			},
			existedObjects: []client.Object{
				existingDWOC(&controllerv1alpha1.OperatorConfiguration{
					Workspace: &controllerv1alpha1.WorkspaceConfig{},
				}),
			},
			expectedOperatorConfig: &controllerv1alpha1.OperatorConfiguration{
				Workspace: &controllerv1alpha1.WorkspaceConfig{
					ContainerSecurityContext: defaultBuildCapabilitiesSecurityContext(),
				},
			},
		},
		{
			name: "Update existing DevWorkspaceOperatorConfig by removing Container Security Context",
			devEnvironments: chev2.CheClusterDevEnvironments{
				DisableContainerBuildCapabilities: new(true),
				DisableContainerRunCapabilities:   new(true),
			},
			existedObjects: []client.Object{
				existingDWOC(&controllerv1alpha1.OperatorConfiguration{
					Workspace: &controllerv1alpha1.WorkspaceConfig{
						ContainerSecurityContext: defaultBuildCapabilitiesSecurityContext(),
					},
				}),
			},
			expectedOperatorConfig: &controllerv1alpha1.OperatorConfiguration{
				Workspace: &controllerv1alpha1.WorkspaceConfig{},
			},
		},
		{
			name: "Create DevWorkspaceOperatorConfig with Container Security Context if all capabilities enabled",
			devEnvironments: chev2.CheClusterDevEnvironments{
				WorkspacesPodAnnotations: map[string]string{
					"annotation_1": "value_1",
					"annotation_2": "value_1",
				},
				DisableContainerBuildCapabilities: new(false),
				DisableContainerRunCapabilities:   new(false),
				ContainerRunConfiguration: &chev2.ContainerRunConfiguration{
					OpenShiftSecurityContextConstraint: "container-run",
					WorkspacesPodAnnotations: map[string]string{
						"annotation_1": "value_2",
						"annotation_3": "value_2",
					},
					ContainerSecurityContext: &corev1.SecurityContext{
						ProcMount: &unmasked,
						Capabilities: &corev1.Capabilities{
							Add: []corev1.Capability{"SETUID", "SETGID"},
						},
					},
				},
			},
			expectedOperatorConfig: &controllerv1alpha1.OperatorConfiguration{
				Workspace: &controllerv1alpha1.WorkspaceConfig{
					HostUsers: new(false),
					PodAnnotations: map[string]string{
						"annotation_1": "value_2",
						"annotation_2": "value_1",
						"annotation_3": "value_2",
					},
					ContainerSecurityContext: &corev1.SecurityContext{
						ProcMount: &unmasked,
						Capabilities: &corev1.Capabilities{
							Add: []corev1.Capability{"SETUID", "SETGID"},
						},
					},
				},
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

			diff := cmp.Diff(testCase.expectedOperatorConfig, config,
				cmp.Options{
					cmpopts.IgnoreFields(controllerv1alpha1.WorkspaceConfig{}, "ServiceAccount", "ProjectCloneConfig", "DeploymentStrategy", "DefaultStorageSize", "StorageClassName", "NetworkPolicy"),
					cmpopts.IgnoreFields(controllerv1alpha1.RoutingConfig{}, "TLSCertificateConfigmapRef"),
				})
			assert.Empty(t, diff)
		})
	}
}

func TestReconcileDevWorkspaceContainerSecurityContext(t *testing.T) {
	configuredContainerSecurityContext := &corev1.SecurityContext{
		Capabilities: &corev1.Capabilities{
			Add: []corev1.Capability{
				"SYS_TIME",
				"SETGID",
				"SETUID",
			},
			Drop: []corev1.Capability{
				"CHOWN",
				"KILL",
			},
		},
		AllowPrivilegeEscalation: new(false),
	}

	type testCase struct {
		name                             string
		devEnvironments                  chev2.CheClusterDevEnvironments
		existedObjects                   []client.Object
		expectedContainerSecurityContext *corev1.SecurityContext
	}

	testCases := []testCase{
		{
			name: "Create DevWorkspaceOperatorConfig with Container security context",
			devEnvironments: chev2.CheClusterDevEnvironments{
				// We disable container build capabilities so that it does not override the container security context we configured
				DisableContainerBuildCapabilities: new(true),
				DisableContainerRunCapabilities:   new(true),
				Security: chev2.WorkspaceSecurityConfig{
					ContainerSecurityContext: configuredContainerSecurityContext,
				},
			},
			expectedContainerSecurityContext: configuredContainerSecurityContext,
		},
		{
			name: "Updates existing DevWorkspaceOperatorConfig when Container security context is added",
			devEnvironments: chev2.CheClusterDevEnvironments{
				DisableContainerBuildCapabilities: new(true),
				DisableContainerRunCapabilities:   new(true),
				Security: chev2.WorkspaceSecurityConfig{
					ContainerSecurityContext: configuredContainerSecurityContext,
				},
			},
			existedObjects: []client.Object{
				existingDWOC(nil),
			},
			expectedContainerSecurityContext: configuredContainerSecurityContext,
		},
		{
			name: "Updates existing DevWorkspaceOperatorConfig when Container security is changed",
			devEnvironments: chev2.CheClusterDevEnvironments{
				DisableContainerBuildCapabilities: new(true),
				DisableContainerRunCapabilities:   new(true),
				Security: chev2.WorkspaceSecurityConfig{
					ContainerSecurityContext: configuredContainerSecurityContext,
				},
			},
			existedObjects: []client.Object{
				existingDWOC(&controllerv1alpha1.OperatorConfiguration{
					Workspace: &controllerv1alpha1.WorkspaceConfig{
						ContainerSecurityContext: &corev1.SecurityContext{
							Capabilities: &corev1.Capabilities{
								Add:  []corev1.Capability{"KILL"},
								Drop: []corev1.Capability{"SYS_TIME"},
							},
							AllowPrivilegeEscalation: new(true),
						},
					},
				}),
			},
			expectedContainerSecurityContext: configuredContainerSecurityContext,
		},
		{
			name: "Updates existing DevWorkspaceOperatorConfig when Container security is removed",
			devEnvironments: chev2.CheClusterDevEnvironments{
				DisableContainerBuildCapabilities: new(true),
				DisableContainerRunCapabilities:   new(true),
			},
			existedObjects: []client.Object{
				existingDWOC(&controllerv1alpha1.OperatorConfiguration{
					Workspace: &controllerv1alpha1.WorkspaceConfig{
						ContainerSecurityContext: &corev1.SecurityContext{
							Capabilities: &corev1.Capabilities{
								Add:  []corev1.Capability{"KILL"},
								Drop: []corev1.Capability{"SYS_TIME"},
							},
							AllowPrivilegeEscalation: new(true),
						},
					},
				}),
			},
			expectedContainerSecurityContext: nil,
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

			expected := testCase.expectedContainerSecurityContext
			actual := config.Workspace.ContainerSecurityContext

			sortCapabilities := func(capabilities []corev1.Capability) func(i, j int) bool {
				return func(i, j int) bool {
					return capabilities[i] > capabilities[j]
				}
			}
			if expected != nil {
				sort.Slice(expected.Capabilities.Add, sortCapabilities(expected.Capabilities.Add))
				sort.Slice(expected.Capabilities.Drop, sortCapabilities(expected.Capabilities.Drop))
			}
			if actual != nil {
				sort.Slice(actual.Capabilities.Add, sortCapabilities(actual.Capabilities.Add))
				sort.Slice(actual.Capabilities.Drop, sortCapabilities(actual.Capabilities.Drop))
			}

			assert.Equal(t, expected, actual,
				fmt.Sprintf("Did not get expected ContainerSecurityContext.\nDiff:%s", cmp.Diff(expected, actual)))
		})
	}
}

func TestReconcileDevWorkspacePodSecurityContext(t *testing.T) {
	configuredPodSecurityContext := &corev1.PodSecurityContext{
		RunAsUser:    new(int64(0)),
		RunAsGroup:   new(int64(0)),
		RunAsNonRoot: new(false),
	}

	type testCase struct {
		name                       string
		devEnvironments            chev2.CheClusterDevEnvironments
		existedObjects             []client.Object
		expectedPodSecurityContext *corev1.PodSecurityContext
	}

	testCases := []testCase{
		{
			name: "Create DevWorkspaceOperatorConfig with Pod security context",
			devEnvironments: chev2.CheClusterDevEnvironments{
				Security: chev2.WorkspaceSecurityConfig{
					PodSecurityContext: configuredPodSecurityContext,
				},
			},
			expectedPodSecurityContext: configuredPodSecurityContext,
		},
		{
			name: "Updates existing DevWorkspaceOperatorConfig with Pod security context",
			devEnvironments: chev2.CheClusterDevEnvironments{
				Security: chev2.WorkspaceSecurityConfig{
					PodSecurityContext: configuredPodSecurityContext,
				},
			},
			existedObjects: []client.Object{
				existingDWOC(nil),
			},
			expectedPodSecurityContext: configuredPodSecurityContext,
		},
		{
			name: "Updates existing DevWorkspaceOperatorConfig when Pod security context is changed",
			devEnvironments: chev2.CheClusterDevEnvironments{
				Security: chev2.WorkspaceSecurityConfig{
					PodSecurityContext: configuredPodSecurityContext,
				},
			},
			existedObjects: []client.Object{
				existingDWOC(&controllerv1alpha1.OperatorConfiguration{
					Workspace: &controllerv1alpha1.WorkspaceConfig{
						PodSecurityContext: &corev1.PodSecurityContext{
							RunAsUser:          new(int64(1000)),
							RunAsGroup:         new(int64(10001)),
							RunAsNonRoot:       new(true),
							SupplementalGroups: []int64{5},
						},
					},
				}),
			},
			expectedPodSecurityContext: configuredPodSecurityContext,
		},
		{
			name:            "Updates existing DevWorkspaceOperatorConfig when Pod security context is removed",
			devEnvironments: chev2.CheClusterDevEnvironments{},
			existedObjects: []client.Object{
				existingDWOC(&controllerv1alpha1.OperatorConfiguration{
					Workspace: &controllerv1alpha1.WorkspaceConfig{
						PodSecurityContext: &corev1.PodSecurityContext{
							RunAsUser:          new(int64(1000)),
							RunAsGroup:         new(int64(10001)),
							RunAsNonRoot:       new(true),
							SupplementalGroups: []int64{5},
						},
					},
				}),
			},
			expectedPodSecurityContext: nil,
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

			expected := testCase.expectedPodSecurityContext
			actual := config.Workspace.PodSecurityContext

			assert.Equal(t, expected, actual,
				fmt.Sprintf("Did not get expected PodSecurityContext.\nDiff:%s", cmp.Diff(expected, actual)))
		})
	}
}

// defaultBuildCapabilitiesSecurityContext returns the container security context
// that the operator applies when only container build capabilities are enabled.
func defaultBuildCapabilitiesSecurityContext() *corev1.SecurityContext {
	return &corev1.SecurityContext{
		Capabilities: &corev1.Capabilities{
			Add: []corev1.Capability{
				"SETGID",
				"SETUID",
			},
		},
		AllowPrivilegeEscalation: new(true),
	}
}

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
	"github.com/google/go-cmp/cmp/cmpopts"
	"github.com/stretchr/testify/assert"
	corev1 "k8s.io/api/core/v1"
)

func TestReconcileDevWorkspaceConfigProgressTimeout(t *testing.T) {
	type testCase struct {
		name                   string
		devEnvironments        chev2.CheClusterDevEnvironments
		existedObjects         []client.Object
		expectedOperatorConfig *controllerv1alpha1.OperatorConfiguration
	}

	testCases := []testCase{
		{
			name: "Create DevWorkspaceOperatorConfig with progressTimeout",
			devEnvironments: chev2.CheClusterDevEnvironments{
				DisableContainerBuildCapabilities: new(true),
				StartTimeoutSeconds:               new(int32(600)),
			},
			expectedOperatorConfig: &controllerv1alpha1.OperatorConfiguration{
				Workspace: &controllerv1alpha1.WorkspaceConfig{
					ProgressTimeout:    "600s",
					DeploymentStrategy: "Recreate",
				},
			},
		},
		{
			name: "Update existing DevWorkspaceOperatorConfig by adding progressTimeout",
			devEnvironments: chev2.CheClusterDevEnvironments{
				DisableContainerBuildCapabilities: new(true),
				StartTimeoutSeconds:               new(int32(600)),
			},
			existedObjects: []client.Object{
				existingDWOC(&controllerv1alpha1.OperatorConfiguration{
					Workspace: &controllerv1alpha1.WorkspaceConfig{},
				}),
			},
			expectedOperatorConfig: &controllerv1alpha1.OperatorConfiguration{
				Workspace: &controllerv1alpha1.WorkspaceConfig{
					ProgressTimeout: "600s",
				},
			},
		},
		{
			name: "Update existing DevWorkspaceOperatorConfig by overwriting progressTimeout",
			devEnvironments: chev2.CheClusterDevEnvironments{
				DisableContainerBuildCapabilities: new(true),
				StartTimeoutSeconds:               new(int32(420)),
			},
			existedObjects: []client.Object{
				existingDWOC(&controllerv1alpha1.OperatorConfiguration{
					Workspace: &controllerv1alpha1.WorkspaceConfig{
						ProgressTimeout: "1h30m",
					},
				}),
			},
			expectedOperatorConfig: &controllerv1alpha1.OperatorConfiguration{
				Workspace: &controllerv1alpha1.WorkspaceConfig{
					ProgressTimeout: "420s",
				},
			},
		},
		{
			name: "Update existing DevWorkspaceOperatorConfig by removing progressTimeout",
			devEnvironments: chev2.CheClusterDevEnvironments{
				DisableContainerBuildCapabilities: new(true),
			},
			existedObjects: []client.Object{
				existingDWOC(&controllerv1alpha1.OperatorConfiguration{
					Workspace: &controllerv1alpha1.WorkspaceConfig{
						ProgressTimeout: "1h30m",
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
				ObjectMeta: v1.ObjectMeta{
					Name:      "eclipse-che",
					Namespace: "eclipse-che",
				},
				Spec: chev2.CheClusterSpec{DevEnvironments: testCase.devEnvironments},
			}, nil, testCase.existedObjects...)

			diff := cmp.Diff(testCase.expectedOperatorConfig, config,
				cmp.Options{
					cmpopts.IgnoreFields(controllerv1alpha1.WorkspaceConfig{}, "ServiceAccount", "DefaultStorageSize", "StorageClassName", "ProjectCloneConfig", "DeploymentStrategy", "NetworkPolicy"),
					cmpopts.IgnoreFields(controllerv1alpha1.RoutingConfig{}, "TLSCertificateConfigmapRef"),
				})
			assert.Empty(t, diff)
		})
	}
}

func TestReconcileDevWorkspaceImagePullPolicy(t *testing.T) {
	type testCase struct {
		name                    string
		devEnvironments         chev2.CheClusterDevEnvironments
		existedObjects          []client.Object
		expectedImagePullPolicy string
	}

	testCases := []testCase{
		{
			name:                    "Set specific pull policy",
			devEnvironments:         chev2.CheClusterDevEnvironments{ImagePullPolicy: corev1.PullAlways},
			expectedImagePullPolicy: string(corev1.PullAlways),
		},
		{
			name:                    "Clean up pull policy",
			devEnvironments:         chev2.CheClusterDevEnvironments{ImagePullPolicy: ""},
			expectedImagePullPolicy: "",
			existedObjects: []client.Object{
				existingDWOC(&controllerv1alpha1.OperatorConfiguration{
					Workspace: &controllerv1alpha1.WorkspaceConfig{
						ImagePullPolicy: string(corev1.PullAlways),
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

			assert.Equal(t, testCase.expectedImagePullPolicy, config.Workspace.ImagePullPolicy)
		})
	}
}

func TestReconcileDevWorkspaceConfigPersistUserHome(t *testing.T) {
	type testCase struct {
		name                   string
		devEnvironments        chev2.CheClusterDevEnvironments
		existedObjects         []client.Object
		expectedOperatorConfig *controllerv1alpha1.OperatorConfiguration
	}

	testCases := []testCase{
		{
			name: "Create DevWorkspaceOperatorConfig when PersistUserHome is enabled",
			devEnvironments: chev2.CheClusterDevEnvironments{
				PersistUserHome: &chev2.PersistentHomeConfig{
					Enabled: new(true),
				},
			},
			expectedOperatorConfig: &controllerv1alpha1.OperatorConfiguration{
				Workspace: &controllerv1alpha1.WorkspaceConfig{
					PersistUserHome: &controllerv1alpha1.PersistentHomeConfig{
						Enabled: new(true),
					},
				},
			},
		},
		{
			name: "Update existing DevWorkspaceOperatorConfig that does not have PersistUserHome config defined, when PersistUserHome is enabled",
			devEnvironments: chev2.CheClusterDevEnvironments{
				PersistUserHome: &chev2.PersistentHomeConfig{
					Enabled: new(true),
				},
			},
			existedObjects: []client.Object{
				existingDWOC(nil),
			},
			expectedOperatorConfig: &controllerv1alpha1.OperatorConfiguration{
				Workspace: &controllerv1alpha1.WorkspaceConfig{
					PersistUserHome: &controllerv1alpha1.PersistentHomeConfig{
						Enabled: new(true),
					},
				},
			},
		},
		{
			name: "Set DevWorkspaceOperatorConfig PersistUserHome enabled when PersistUserHome is enabled",
			devEnvironments: chev2.CheClusterDevEnvironments{
				PersistUserHome: &chev2.PersistentHomeConfig{
					Enabled: new(true),
				},
			},
			existedObjects: []client.Object{
				existingDWOC(&controllerv1alpha1.OperatorConfiguration{
					Workspace: &controllerv1alpha1.WorkspaceConfig{
						PersistUserHome: &controllerv1alpha1.PersistentHomeConfig{
							Enabled: new(false),
						},
					},
				}),
			},
			expectedOperatorConfig: &controllerv1alpha1.OperatorConfiguration{
				Workspace: &controllerv1alpha1.WorkspaceConfig{
					PersistUserHome: &controllerv1alpha1.PersistentHomeConfig{
						Enabled: new(true),
					},
				},
			},
		},
		{
			name: "Set DevWorkspaceOperatorConfig PersistUserHome disableInitContainer to true",
			devEnvironments: chev2.CheClusterDevEnvironments{
				PersistUserHome: &chev2.PersistentHomeConfig{
					Enabled:              new(true),
					DisableInitContainer: new(true),
				},
			},
			existedObjects: []client.Object{
				existingDWOC(&controllerv1alpha1.OperatorConfiguration{
					Workspace: &controllerv1alpha1.WorkspaceConfig{
						PersistUserHome: &controllerv1alpha1.PersistentHomeConfig{
							Enabled: new(false),
						},
					},
				}),
			},
			expectedOperatorConfig: &controllerv1alpha1.OperatorConfiguration{
				Workspace: &controllerv1alpha1.WorkspaceConfig{
					PersistUserHome: &controllerv1alpha1.PersistentHomeConfig{
						Enabled:              new(true),
						DisableInitContainer: new(true),
					},
				},
			},
		},
		{
			name: "Set DevWorkspaceOperatorConfig PersistUserHome disableInitContainer to false when initially true",
			devEnvironments: chev2.CheClusterDevEnvironments{
				PersistUserHome: &chev2.PersistentHomeConfig{
					Enabled:              new(true),
					DisableInitContainer: new(false),
				},
			},
			existedObjects: []client.Object{
				existingDWOC(&controllerv1alpha1.OperatorConfiguration{
					Workspace: &controllerv1alpha1.WorkspaceConfig{
						PersistUserHome: &controllerv1alpha1.PersistentHomeConfig{
							Enabled:              new(true),
							DisableInitContainer: new(true),
						},
					},
				}),
			},
			expectedOperatorConfig: &controllerv1alpha1.OperatorConfiguration{
				Workspace: &controllerv1alpha1.WorkspaceConfig{
					PersistUserHome: &controllerv1alpha1.PersistentHomeConfig{
						Enabled:              new(true),
						DisableInitContainer: new(false),
					},
				},
			},
		},
		{
			name: "Set DevWorkspaceOperatorConfig PersistUserHome disabled when PersistUserHome is disabled",
			devEnvironments: chev2.CheClusterDevEnvironments{
				PersistUserHome: &chev2.PersistentHomeConfig{
					Enabled: new(false),
				},
			},
			existedObjects: []client.Object{
				existingDWOC(&controllerv1alpha1.OperatorConfiguration{
					Workspace: &controllerv1alpha1.WorkspaceConfig{
						PersistUserHome: &controllerv1alpha1.PersistentHomeConfig{
							Enabled: new(true),
						},
					},
				}),
			},
			expectedOperatorConfig: &controllerv1alpha1.OperatorConfiguration{
				Workspace: &controllerv1alpha1.WorkspaceConfig{
					PersistUserHome: &controllerv1alpha1.PersistentHomeConfig{
						Enabled: new(false),
					},
				},
			},
		},
		{
			name:            "Remove PersistUserHome config from existing DevWorkspaceOperatorConfig when PersistUserHome is removed from Che Cluster",
			devEnvironments: chev2.CheClusterDevEnvironments{},
			existedObjects: []client.Object{
				existingDWOC(&controllerv1alpha1.OperatorConfiguration{
					Workspace: &controllerv1alpha1.WorkspaceConfig{
						PersistUserHome: &controllerv1alpha1.PersistentHomeConfig{
							Enabled: new(true),
						},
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
				ObjectMeta: v1.ObjectMeta{
					Name:      "eclipse-che",
					Namespace: "eclipse-che",
				},
				Spec: chev2.CheClusterSpec{DevEnvironments: testCase.devEnvironments},
			}, nil, testCase.existedObjects...)

			diff := cmp.Diff(testCase.expectedOperatorConfig, config, cmp.Options{
				cmpopts.IgnoreFields(controllerv1alpha1.WorkspaceConfig{}, "ServiceAccount", "DeploymentStrategy", "ContainerSecurityContext", "NetworkPolicy"),
				cmpopts.IgnoreFields(controllerv1alpha1.RoutingConfig{}, "TLSCertificateConfigmapRef"),
			})
			assert.Empty(t, diff)
		})
	}
}

func TestReconcileDevWorkspaceConfigForInitContainers(t *testing.T) {
	type testCase struct {
		name                   string
		devEnvironments        chev2.CheClusterDevEnvironments
		existedObjects         []client.Object
		expectedInitContainers []corev1.Container
	}

	testCases := []testCase{
		{
			name: "Create DevWorkspaceOperatorConfig with InitContainers",
			devEnvironments: chev2.CheClusterDevEnvironments{
				InitContainers: []corev1.Container{
					{
						Name:  "init-container-1",
						Image: "init-image:latest",
						Command: []string{
							"/bin/sh",
							"-c",
							"echo 'Initializing workspace'",
						},
					},
					{
						Name:  "init-container-2",
						Image: "init-image-2:v1.0",
						Env: []corev1.EnvVar{
							{
								Name:  "INIT_VAR",
								Value: "init-value",
							},
						},
					},
				},
			},
			expectedInitContainers: []corev1.Container{
				{
					Name:  "init-container-1",
					Image: "init-image:latest",
					Command: []string{
						"/bin/sh",
						"-c",
						"echo 'Initializing workspace'",
					},
				},
				{
					Name:  "init-container-2",
					Image: "init-image-2:v1.0",
					Env: []corev1.EnvVar{
						{
							Name:  "INIT_VAR",
							Value: "init-value",
						},
					},
				},
			},
		},
		{
			name:                   "Create DevWorkspaceOperatorConfig without InitContainers",
			devEnvironments:        chev2.CheClusterDevEnvironments{},
			expectedInitContainers: nil,
		},
		{
			name: "Update DevWorkspaceOperatorConfig with InitContainers",
			devEnvironments: chev2.CheClusterDevEnvironments{
				InitContainers: []corev1.Container{
					{
						Name:  "new-init-container",
						Image: "new-init:v2.0",
						VolumeMounts: []corev1.VolumeMount{
							{
								Name:      "config-volume",
								MountPath: "/etc/config",
							},
						},
					},
				},
			},
			existedObjects: []client.Object{
				existingDWOC(&controllerv1alpha1.OperatorConfiguration{
					Workspace: &controllerv1alpha1.WorkspaceConfig{
						InitContainers: []corev1.Container{
							{
								Name:  "old-init-container",
								Image: "old-init:v1.0",
							},
						},
					},
				}),
			},
			expectedInitContainers: []corev1.Container{
				{
					Name:  "new-init-container",
					Image: "new-init:v2.0",
					VolumeMounts: []corev1.VolumeMount{
						{
							Name:      "config-volume",
							MountPath: "/etc/config",
						},
					},
				},
			},
		},
		{
			name:                   "Clear InitContainers from DevWorkspaceOperatorConfig",
			devEnvironments:        chev2.CheClusterDevEnvironments{},
			expectedInitContainers: nil,
			existedObjects: []client.Object{
				existingDWOC(&controllerv1alpha1.OperatorConfiguration{
					Workspace: &controllerv1alpha1.WorkspaceConfig{
						InitContainers: []corev1.Container{
							{
								Name:  "init-to-remove",
								Image: "init:v1.0",
							},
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

			assert.Equal(t, testCase.expectedInitContainers, config.Workspace.InitContainers)
		})
	}
}

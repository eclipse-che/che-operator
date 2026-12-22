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
	"regexp"
	"testing"

	v1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	controllerv1alpha1 "github.com/devfile/devworkspace-operator/apis/controller/v1alpha1"
	chev2 "github.com/eclipse-che/che-operator/api/v2"
	"github.com/eclipse-che/che-operator/pkg/common/infrastructure"
	"github.com/eclipse-che/che-operator/pkg/common/test"
	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"github.com/stretchr/testify/assert"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
)

func TestReconcileDevWorkspaceConfigStorage(t *testing.T) {
	var quantity15Gi = resource.MustParse("15Gi")
	var quantity10Gi = resource.MustParse("10Gi")

	type testCase struct {
		name                   string
		devEnvironments        chev2.CheClusterDevEnvironments
		existedObjects         []client.Object
		expectedOperatorConfig *controllerv1alpha1.OperatorConfiguration
	}

	testCases := []testCase{
		{
			name: "Create DevWorkspaceOperatorConfig",
			devEnvironments: chev2.CheClusterDevEnvironments{
				DisableContainerBuildCapabilities: new(true),
			},
			expectedOperatorConfig: &controllerv1alpha1.OperatorConfiguration{
				Workspace: &controllerv1alpha1.WorkspaceConfig{DeploymentStrategy: "Recreate"},
			},
		},
		{
			name: "Create DevWorkspaceOperatorConfig with ephemeral storage strategy",
			devEnvironments: chev2.CheClusterDevEnvironments{
				DisableContainerBuildCapabilities: new(true),
				Storage: chev2.WorkspaceStorage{
					PvcStrategy: ephemeralPVCStorageStrategy,
					PerUserStrategyPvcConfig: &chev2.PVC{
						StorageClass: "test-storage",
						ClaimSize:    "10Gi",
					},
					PerWorkspaceStrategyPvcConfig: &chev2.PVC{
						StorageClass: "test-storage",
						ClaimSize:    "10Gi",
					},
				},
			},
			expectedOperatorConfig: &controllerv1alpha1.OperatorConfiguration{
				Workspace: &controllerv1alpha1.WorkspaceConfig{DeploymentStrategy: "Recreate"},
			},
		},
		{
			name: "Create DevWorkspaceOperatorConfig with StorageClassName only",
			devEnvironments: chev2.CheClusterDevEnvironments{
				DisableContainerBuildCapabilities: new(true),
				Storage: chev2.WorkspaceStorage{
					PvcStrategy: perUserPVCStorageStrategy,
					PerUserStrategyPvcConfig: &chev2.PVC{
						StorageClass: "test-storage",
					},
				},
			},
			expectedOperatorConfig: &controllerv1alpha1.OperatorConfiguration{
				Workspace: &controllerv1alpha1.WorkspaceConfig{
					StorageClassName:   new("test-storage"),
					DeploymentStrategy: "Recreate",
				},
			},
		},
		{
			name: "Create DevWorkspaceOperatorConfig with non empty StorageAccessMode",
			devEnvironments: chev2.CheClusterDevEnvironments{
				DisableContainerBuildCapabilities: new(true),
				Storage: chev2.WorkspaceStorage{
					PvcStrategy: perUserPVCStorageStrategy,
					PerUserStrategyPvcConfig: &chev2.PVC{
						StorageAccessMode: []corev1.PersistentVolumeAccessMode{
							corev1.ReadWriteMany,
						},
					},
				},
			},
			expectedOperatorConfig: &controllerv1alpha1.OperatorConfiguration{
				Workspace: &controllerv1alpha1.WorkspaceConfig{
					StorageAccessMode: []corev1.PersistentVolumeAccessMode{
						corev1.ReadWriteMany,
					},
					DeploymentStrategy: "Recreate",
				},
			},
		},
		{
			name: "Not setting PerUserStrategyPvcConfig should reset DevWorkspaceConfig to default StorageAccessMode",
			devEnvironments: chev2.CheClusterDevEnvironments{
				DisableContainerBuildCapabilities: new(true),
				Storage: chev2.WorkspaceStorage{
					PvcStrategy: perUserPVCStorageStrategy,
				},
			},
			expectedOperatorConfig: &controllerv1alpha1.OperatorConfiguration{
				Workspace: &controllerv1alpha1.WorkspaceConfig{
					DeploymentStrategy: "Recreate",
				},
			},
		},
		{
			name: "Create DevWorkspaceOperatorConfig with nil StorageAccessMode",
			devEnvironments: chev2.CheClusterDevEnvironments{
				DisableContainerBuildCapabilities: new(true),
				Storage: chev2.WorkspaceStorage{
					PvcStrategy: perUserPVCStorageStrategy,
					PerUserStrategyPvcConfig: &chev2.PVC{
						StorageAccessMode: nil,
					},
				},
			},
			expectedOperatorConfig: &controllerv1alpha1.OperatorConfiguration{
				Workspace: &controllerv1alpha1.WorkspaceConfig{
					StorageAccessMode:  nil,
					DeploymentStrategy: "Recreate",
				},
			},
		},
		{
			name: "Create DevWorkspaceOperatorConfig with per-user storage strategy",
			devEnvironments: chev2.CheClusterDevEnvironments{
				DisableContainerBuildCapabilities: new(true),
				Storage: chev2.WorkspaceStorage{
					PvcStrategy: perUserPVCStorageStrategy,
					PerUserStrategyPvcConfig: &chev2.PVC{
						StorageClass: "test-storage",
						ClaimSize:    "15Gi",
					},
				},
			},
			expectedOperatorConfig: &controllerv1alpha1.OperatorConfiguration{
				Workspace: &controllerv1alpha1.WorkspaceConfig{
					StorageClassName: new("test-storage"),
					DefaultStorageSize: &controllerv1alpha1.StorageSizes{
						Common: &quantity15Gi,
					},
					DeploymentStrategy: "Recreate",
				},
			},
		},
		{
			name: "Create DevWorkspaceOperatorConfig with per-workspace storage strategy",
			devEnvironments: chev2.CheClusterDevEnvironments{
				DisableContainerBuildCapabilities: new(true),
				Storage: chev2.WorkspaceStorage{
					PvcStrategy: perWorkspacePVCStorageStrategy,
					PerWorkspaceStrategyPvcConfig: &chev2.PVC{
						StorageClass: "test-storage",
						ClaimSize:    "15Gi",
					},
				},
			},
			expectedOperatorConfig: &controllerv1alpha1.OperatorConfiguration{
				Workspace: &controllerv1alpha1.WorkspaceConfig{
					StorageClassName: new("test-storage"),
					DefaultStorageSize: &controllerv1alpha1.StorageSizes{
						PerWorkspace: &quantity15Gi,
					},
					DeploymentStrategy: "Recreate",
				},
			},
		},
		{
			name: "Update DevWorkspaceOperatorConfig with per-workspace storage strategy",
			devEnvironments: chev2.CheClusterDevEnvironments{
				DisableContainerBuildCapabilities: new(true),
				Storage: chev2.WorkspaceStorage{
					PvcStrategy: perWorkspacePVCStorageStrategy,
					PerWorkspaceStrategyPvcConfig: &chev2.PVC{
						StorageClass: "test-storage",
						ClaimSize:    "15Gi",
					},
				},
			},
			existedObjects: []client.Object{
				existingDWOC(&controllerv1alpha1.OperatorConfiguration{
					Workspace: &controllerv1alpha1.WorkspaceConfig{
						StorageClassName: new("default-storage-class"),
						DefaultStorageSize: &controllerv1alpha1.StorageSizes{
							PerWorkspace: &quantity10Gi,
						},
					},
				}),
			},
			expectedOperatorConfig: &controllerv1alpha1.OperatorConfiguration{
				Workspace: &controllerv1alpha1.WorkspaceConfig{
					StorageClassName: new("test-storage"),
					DefaultStorageSize: &controllerv1alpha1.StorageSizes{
						PerWorkspace: &quantity15Gi,
					},
					DeploymentStrategy: "Recreate",
				},
			},
		},
		{
			name: "Update DevWorkspaceOperatorConfig with per-user storage strategy",
			devEnvironments: chev2.CheClusterDevEnvironments{
				DisableContainerBuildCapabilities: new(true),
				Storage: chev2.WorkspaceStorage{
					PvcStrategy: perUserPVCStorageStrategy,
					PerUserStrategyPvcConfig: &chev2.PVC{
						StorageClass: "test-storage",
						ClaimSize:    "15Gi",
					},
				},
			},
			existedObjects: []client.Object{
				existingDWOC(&controllerv1alpha1.OperatorConfiguration{
					Workspace: &controllerv1alpha1.WorkspaceConfig{
						StorageClassName: new("default-storage-class"),
						DefaultStorageSize: &controllerv1alpha1.StorageSizes{
							Common: &quantity10Gi,
						},
					},
				}),
			},
			expectedOperatorConfig: &controllerv1alpha1.OperatorConfiguration{
				Workspace: &controllerv1alpha1.WorkspaceConfig{
					StorageClassName: new("test-storage"),
					DefaultStorageSize: &controllerv1alpha1.StorageSizes{
						Common: &quantity15Gi,
					},
					DeploymentStrategy: "Recreate",
				},
			},
		},
		{
			name: "Update populated DevWorkspaceOperatorConfig with storage class name, storage strategy and storage size",
			devEnvironments: chev2.CheClusterDevEnvironments{
				DisableContainerBuildCapabilities: new(true),
				Storage: chev2.WorkspaceStorage{
					PvcStrategy: perUserPVCStorageStrategy,
					PerUserStrategyPvcConfig: &chev2.PVC{
						StorageClass: "test-storage",
						ClaimSize:    "15Gi",
					},
				},
			},
			existedObjects: []client.Object{
				existingDWOC(&controllerv1alpha1.OperatorConfiguration{
					Routing: &controllerv1alpha1.RoutingConfig{
						DefaultRoutingClass: "routing-class",
					},
				}),
			},
			expectedOperatorConfig: &controllerv1alpha1.OperatorConfiguration{
				Routing: &controllerv1alpha1.RoutingConfig{
					DefaultRoutingClass: "routing-class",
				},
				Workspace: &controllerv1alpha1.WorkspaceConfig{
					StorageClassName: new("test-storage"),
					DefaultStorageSize: &controllerv1alpha1.StorageSizes{
						Common: &quantity15Gi,
					},
					DeploymentStrategy: "Recreate",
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

			diff := cmp.Diff(testCase.expectedOperatorConfig, config, cmp.Options{
				cmpopts.IgnoreFields(controllerv1alpha1.WorkspaceConfig{}, "ServiceAccount", "NetworkPolicy"),
				cmpopts.IgnoreFields(controllerv1alpha1.RoutingConfig{}, "TLSCertificateConfigmapRef"),
			})
			assert.Empty(t, diff)
		})
	}

	t.Run("Invalid claim size string", func(t *testing.T) {
		test.StartOn(infrastructure.OpenShiftV4)

		cheCluster := &chev2.CheCluster{
			ObjectMeta: v1.ObjectMeta{
				Name:      "eclipse-che",
				Namespace: "eclipse-che",
			},
			Spec: chev2.CheClusterSpec{DevEnvironments: chev2.CheClusterDevEnvironments{
				Storage: chev2.WorkspaceStorage{
					PvcStrategy: perUserPVCStorageStrategy,
					PerUserStrategyPvcConfig: &chev2.PVC{
						StorageClass: "test-storage",
						ClaimSize:    "invalid-ClaimSize",
					},
				},
			}},
		}

		err := reconcileDWOCError(cheCluster)
		assert.Error(t, err)
		assert.Regexp(t, regexp.MustCompile("quantities must match the regular expression"), err.Error(), "error message must match")
	})
}

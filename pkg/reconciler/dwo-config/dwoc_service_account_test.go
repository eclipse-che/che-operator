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

func TestReconcileServiceAccountConfig(t *testing.T) {
	type testCase struct {
		name                   string
		devEnvironments        chev2.CheClusterDevEnvironments
		expectedServiceAccount *controllerv1alpha1.ServiceAccountConfig
	}

	testCases := []testCase{
		{
			name: "Create DevWorkspaceOperatorConfig with ServiceAccount name and default auto-provision",
			devEnvironments: chev2.CheClusterDevEnvironments{
				ServiceAccount: "service-account",
			},
			expectedServiceAccount: &controllerv1alpha1.ServiceAccountConfig{
				ServiceAccountName: "service-account",
				DisableCreation:    new(false),
			},
		},
		{
			name: "Create DevWorkspaceOperatorConfig with ServiceAccount name and auto-provision disabled",
			devEnvironments: chev2.CheClusterDevEnvironments{
				DefaultNamespace: chev2.DefaultNamespace{
					AutoProvision: new(false),
				},
				ServiceAccount: "service-account",
			},
			expectedServiceAccount: &controllerv1alpha1.ServiceAccountConfig{
				ServiceAccountName: "service-account",
				DisableCreation:    new(true),
			},
		},
		{
			name:            "Create DevWorkspaceOperatorConfig with default ServiceAccount config when no service account specified",
			devEnvironments: chev2.CheClusterDevEnvironments{},
			expectedServiceAccount: &controllerv1alpha1.ServiceAccountConfig{
				DisableCreation: new(false),
			},
		},
		{
			name: "Create DevWorkspaceOperatorConfig with default ServiceAccount config when auto-provision disabled without service account",
			devEnvironments: chev2.CheClusterDevEnvironments{
				DefaultNamespace: chev2.DefaultNamespace{
					AutoProvision: new(false),
				},
			},
			expectedServiceAccount: &controllerv1alpha1.ServiceAccountConfig{
				DisableCreation: new(false),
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
			}, nil)

			assert.Equal(t, testCase.expectedServiceAccount, config.Workspace.ServiceAccount)
		})
	}
}

func TestReconcileDevWorkspaceConfigServiceAccountTokens(t *testing.T) {
	type testCase struct {
		name            string
		devEnvironments chev2.CheClusterDevEnvironments
		existedObjects  []client.Object
		expectedTokens  []controllerv1alpha1.ServiceAccountToken
	}

	testCases := []testCase{
		{
			name: "Create DevWorkspaceOperatorConfig with ServiceAccountTokens",
			devEnvironments: chev2.CheClusterDevEnvironments{
				ServiceAccountTokens: []controllerv1alpha1.ServiceAccountToken{
					{
						Name:              "test-token-1",
						MountPath:         "/var/run/secrets/tokens",
						Audience:          "openshift",
						ExpirationSeconds: 3600,
					},
					{
						Name:              "test-token-2",
						MountPath:         "/var/run/secrets/tokens",
						Audience:          "kubernetes",
						ExpirationSeconds: 180,
					},
				},
			},
			expectedTokens: []controllerv1alpha1.ServiceAccountToken{
				{
					Name:              "test-token-1",
					MountPath:         "/var/run/secrets/tokens",
					Audience:          "openshift",
					ExpirationSeconds: 3600,
				},
				{
					Name:              "test-token-2",
					MountPath:         "/var/run/secrets/tokens",
					Audience:          "kubernetes",
					ExpirationSeconds: 180,
				},
			},
		},
		{
			name: "Update existing DevWorkspaceOperatorConfig when ServiceAccountTokens are added",
			devEnvironments: chev2.CheClusterDevEnvironments{
				ServiceAccountTokens: []controllerv1alpha1.ServiceAccountToken{
					{
						Name:              "test-token",
						MountPath:         "/var/run/secrets/tokens",
						Audience:          "openshift",
						ExpirationSeconds: 3600,
					},
					{
						Name:              "test-token-2",
						MountPath:         "/var/run/secrets/tokens",
						Audience:          "kubernetes",
						ExpirationSeconds: 180,
					},
				},
			},
			existedObjects: []client.Object{
				existingDWOC(nil),
			},
			expectedTokens: []controllerv1alpha1.ServiceAccountToken{
				{
					Name:              "test-token",
					MountPath:         "/var/run/secrets/tokens",
					Audience:          "openshift",
					ExpirationSeconds: 3600,
				},
				{
					Name:              "test-token-2",
					MountPath:         "/var/run/secrets/tokens",
					Audience:          "kubernetes",
					ExpirationSeconds: 180,
				},
			},
		},
		{
			name: "Update existing DevWorkspaceOperatorConfig when ServiceAccountTokens are changed",
			devEnvironments: chev2.CheClusterDevEnvironments{
				ServiceAccountTokens: []controllerv1alpha1.ServiceAccountToken{
					{
						Name:              "new-token",
						MountPath:         "/var/run/secrets/tokens",
						Audience:          "openshift",
						ExpirationSeconds: 3600,
					},
				},
			},
			existedObjects: []client.Object{
				existingDWOC(&controllerv1alpha1.OperatorConfiguration{
					Workspace: &controllerv1alpha1.WorkspaceConfig{
						ServiceAccount: &controllerv1alpha1.ServiceAccountConfig{
							ServiceAccountTokens: []controllerv1alpha1.ServiceAccountToken{
								{
									Name:              "old-token",
									MountPath:         "/var/run/secrets/tokens",
									Audience:          "openshift",
									ExpirationSeconds: 60,
								},
							},
						},
					},
				}),
			},
			expectedTokens: []controllerv1alpha1.ServiceAccountToken{
				{
					Name:              "new-token",
					MountPath:         "/var/run/secrets/tokens",
					Audience:          "openshift",
					ExpirationSeconds: 3600,
				},
			},
		},
		{
			name: "Update existing DevWorkspaceOperatorConfig when ServiceAccountTokens are removed",
			devEnvironments: chev2.CheClusterDevEnvironments{
				ServiceAccountTokens: []controllerv1alpha1.ServiceAccountToken{},
			},
			existedObjects: []client.Object{
				existingDWOC(&controllerv1alpha1.OperatorConfiguration{
					Workspace: &controllerv1alpha1.WorkspaceConfig{
						ServiceAccount: &controllerv1alpha1.ServiceAccountConfig{
							ServiceAccountTokens: []controllerv1alpha1.ServiceAccountToken{
								{
									Name:              "test-token",
									MountPath:         "/var/run/secrets/tokens",
									Audience:          "openshift",
									ExpirationSeconds: 3600,
								},
								{
									Name:              "test-token-2",
									MountPath:         "/var/run/secrets/tokens",
									Audience:          "kubernetes",
									ExpirationSeconds: 180,
								},
							},
						},
					},
				}),
			},
			expectedTokens: nil,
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

			assert.Equal(t, testCase.expectedTokens, config.Workspace.ServiceAccount.ServiceAccountTokens)
		})
	}
}

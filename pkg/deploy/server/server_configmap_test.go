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

package server

import (
	"testing"

	"github.com/eclipse-che/che-operator/pkg/common/infrastructure"
	defaults "github.com/eclipse-che/che-operator/pkg/common/operator-defaults"
	"github.com/eclipse-che/che-operator/pkg/common/utils"
	"github.com/eclipse-che/che-operator/pkg/deploy"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/eclipse-che/che-operator/pkg/common/test"
	"github.com/stretchr/testify/assert"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"

	chev2 "github.com/eclipse-che/che-operator/api/v2"
)

func TestGetConfigMapData(t *testing.T) {
	type testCase struct {
		name         string
		cheCluster   *chev2.CheCluster
		initObjects  []runtime.Object
		expectedData map[string]string
	}

	testCases := []testCase{
		{
			name:        "Test defaults",
			initObjects: []runtime.Object{},
			cheCluster: &chev2.CheCluster{
				ObjectMeta: metav1.ObjectMeta{
					Namespace: "eclipse-che",
					Name:      "eclipse-che",
				},
				Spec: chev2.CheClusterSpec{
					Components: chev2.CheClusterComponents{
						CheServer: chev2.CheServer{
							ExtraProperties: map[string]string{
								"EXTRA_PROPERTY": "extra-value",
							},
							Proxy: &chev2.Proxy{
								Url:  "http://127.0.0.1",
								Port: "8080",
							},
						},
					},
					Networking: chev2.CheClusterSpecNetworking{
						Auth: chev2.Auth{
							IdentityProviderURL: "http://identity-provider",
						},
					},
				},
				Status: chev2.CheClusterStatus{
					CheURL: "https://che.che",
				},
			},
			expectedData: map[string]string{
				"EXTRA_PROPERTY":            "extra-value",
				"JAVA_OPTS":                 "-XX:MaxRAMPercentage=85.0 -Dhttp.proxyHost=127.0.0.1 -Dhttp.proxyPort=8080 -Dhttps.proxyHost=127.0.0.1 -Dhttps.proxyPort=8080 -Dhttp.nonProxyHosts=''",
				"CHE_HOST":                  "che.che",
				"CHE_PORT":                  "8080",
				"CHE_DEBUG_SERVER":          "false",
				"CHE_LOG_LEVEL":             "INFO",
				"CHE_METRICS_ENABLED":       "false",
				"CHE_INFRASTRUCTURE_ACTIVE": "openshift",
				"CHE_INFRA_KUBERNETES_USER__CLUSTER__ROLES":           "eclipse-che-cheworkspaces-clusterrole,eclipse-che-cheworkspaces-devworkspace-clusterrole",
				"CHE_INFRA_KUBERNETES_NAMESPACE_DEFAULT":              "<username>-" + defaults.GetCheFlavor(),
				"CHE_INFRA_KUBERNETES_NAMESPACE_CREATION__ALLOWED":    "true",
				"KUBERNETES_LABELS":                                   labels.FormatLabels(deploy.GetLabels(defaults.GetCheFlavor())),
				"HTTP2_DISABLE":                                       "true",
				"CHE_OIDC_AUTH__SERVER__URL":                          "http://identity-provider",
				"CHE_INFRA_OPENSHIFT_OAUTH__ENABLED":                  "true",
				"CHE_INFRA_OPENSHIFT__KUBERNETES_NAMESPACES_CREATION": "false",
				"CHE_OAUTH_TOKEN__REFRESH_ENABLED":                    "false",
				"CHE_OAUTH_TOKEN__REFRESH_PERIOD__SEC":                "600",
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			test.StartOn(infrastructure.OpenShiftV4)

			cheCtx := test.NewCheContextBuilder().WithCheCluster(testCase.cheCluster).Build()
			cheCtx.Proxy.HttpProxy = "http://127.0.0.1:8080"
			cheCtx.Proxy.HttpHost = "127.0.0.1"
			cheCtx.Proxy.HttpPort = "8080"
			cheCtx.Proxy.HttpsProxy = "http://127.0.0.1:8080"
			cheCtx.Proxy.HttpsHost = "127.0.0.1"
			cheCtx.Proxy.HttpsPort = "8080"

			serverReconciler := NewCheServerReconciler()
			actualData, err := serverReconciler.getConfigMapData(cheCtx)

			assert.NoError(t, err)
			assert.Equal(t, testCase.expectedData, actualData)
		})
	}
}

func TestGetConfigMapDataWithServerEndpoints(t *testing.T) {
	type testCase struct {
		name         string
		initObjects  []client.Object
		cheCluster   *chev2.CheCluster
		expectedData map[string]string
	}

	testCases := []testCase{
		{
			name: "Test use endpoint from secret",
			initObjects: []client.Object{
				&corev1.Secret{
					TypeMeta: metav1.TypeMeta{
						Kind:       "Secret",
						APIVersion: "v1",
					},
					ObjectMeta: metav1.ObjectMeta{
						Name:      "bitbucket-oauth-config",
						Namespace: "eclipse-che",
						Labels: map[string]string{
							"app.kubernetes.io/part-of":   "che.eclipse.org",
							"app.kubernetes.io/component": "oauth-scm-configuration",
						},
						Annotations: map[string]string{
							"che.eclipse.org/oauth-scm-server":    "bitbucket",
							"che.eclipse.org/scm-server-endpoint": "bitbucket_endpoint",
						},
					},
				},
				&corev1.Secret{
					TypeMeta: metav1.TypeMeta{
						Kind:       "Secret",
						APIVersion: "v1",
					},
					ObjectMeta: metav1.ObjectMeta{
						Name:      "azure-devops-oauth-config",
						Namespace: "eclipse-che",
						Labels: map[string]string{
							"app.kubernetes.io/part-of":   "che.eclipse.org",
							"app.kubernetes.io/component": "oauth-scm-configuration",
						},
						Annotations: map[string]string{
							"che.eclipse.org/oauth-scm-server":    "azure-devops",
							"che.eclipse.org/scm-server-endpoint": "azure-devops_endpoint",
						},
					},
				},
			},
			cheCluster: &chev2.CheCluster{
				ObjectMeta: metav1.ObjectMeta{
					Namespace: "eclipse-che",
					Name:      "eclipse-che",
				},
			},
			expectedData: map[string]string{
				"CHE_INTEGRATION_BITBUCKET_SERVER__ENDPOINTS":    "bitbucket_endpoint",
				"CHE_INTEGRATION_AZURE_DEVOPS_SERVER__ENDPOINTS": "azure-devops_endpoint",
			},
		},
		{
			name:        "Test use endpoint from extra properties",
			initObjects: []client.Object{},
			cheCluster: &chev2.CheCluster{
				ObjectMeta: metav1.ObjectMeta{
					Namespace: "eclipse-che",
					Name:      "eclipse-che",
				},
				Spec: chev2.CheClusterSpec{
					Components: chev2.CheClusterComponents{
						CheServer: chev2.CheServer{
							ExtraProperties: map[string]string{
								"CHE_INTEGRATION_BITBUCKET_SERVER__ENDPOINTS":    "bitbucket_endpoint",
								"CHE_INTEGRATION_AZURE_DEVOPS_SERVER__ENDPOINTS": "azure-devops_endpoint",
							},
						},
					},
				},
			},
			expectedData: map[string]string{
				"CHE_INTEGRATION_BITBUCKET_SERVER__ENDPOINTS":    "bitbucket_endpoint",
				"CHE_INTEGRATION_AZURE_DEVOPS_SERVER__ENDPOINTS": "azure-devops_endpoint",
			},
		},
		{
			name: "Test duplicate endpoints",
			initObjects: []client.Object{
				&corev1.Secret{
					TypeMeta: metav1.TypeMeta{
						Kind:       "Secret",
						APIVersion: "v1",
					},
					ObjectMeta: metav1.ObjectMeta{
						Name:      "bitbucket-oauth-config",
						Namespace: "eclipse-che",
						Labels: map[string]string{
							"app.kubernetes.io/part-of":   "che.eclipse.org",
							"app.kubernetes.io/component": "oauth-scm-configuration",
						},
						Annotations: map[string]string{
							"che.eclipse.org/oauth-scm-server":    "bitbucket",
							"che.eclipse.org/scm-server-endpoint": "bitbucket_endpoint",
						},
					},
				},
				&corev1.Secret{
					TypeMeta: metav1.TypeMeta{
						Kind:       "Secret",
						APIVersion: "v1",
					},
					ObjectMeta: metav1.ObjectMeta{
						Name:      "azure-devops-oauth-config",
						Namespace: "eclipse-che",
						Labels: map[string]string{
							"app.kubernetes.io/part-of":   "che.eclipse.org",
							"app.kubernetes.io/component": "oauth-scm-configuration",
						},
						Annotations: map[string]string{
							"che.eclipse.org/oauth-scm-server":    "azure-devops",
							"che.eclipse.org/scm-server-endpoint": "azure-devops_endpoint",
						},
					},
				},
			},
			cheCluster: &chev2.CheCluster{
				ObjectMeta: metav1.ObjectMeta{
					Namespace: "eclipse-che",
					Name:      "eclipse-che",
				},
				Spec: chev2.CheClusterSpec{
					Components: chev2.CheClusterComponents{
						CheServer: chev2.CheServer{
							ExtraProperties: map[string]string{
								"CHE_INTEGRATION_BITBUCKET_SERVER__ENDPOINTS":    "bitbucket_endpoint",
								"CHE_INTEGRATION_AZURE_DEVOPS_SERVER__ENDPOINTS": "azure-devops_endpoint",
							},
						},
					},
				},
			},
			expectedData: map[string]string{
				"CHE_INTEGRATION_BITBUCKET_SERVER__ENDPOINTS":    "bitbucket_endpoint",
				"CHE_INTEGRATION_AZURE_DEVOPS_SERVER__ENDPOINTS": "azure-devops_endpoint",
			},
		},
		{
			name: "Test update endpoints",
			initObjects: []client.Object{
				&corev1.Secret{
					TypeMeta: metav1.TypeMeta{
						Kind:       "Secret",
						APIVersion: "v1",
					},
					ObjectMeta: metav1.ObjectMeta{
						Name:      "bitbucket-oauth-config",
						Namespace: "eclipse-che",
						Labels: map[string]string{
							"app.kubernetes.io/part-of":   "che.eclipse.org",
							"app.kubernetes.io/component": "oauth-scm-configuration",
						},
						Annotations: map[string]string{
							"che.eclipse.org/oauth-scm-server":    "bitbucket",
							"che.eclipse.org/scm-server-endpoint": "bitbucket_endpoint_1",
						},
					},
				},
				&corev1.Secret{
					TypeMeta: metav1.TypeMeta{
						Kind:       "Secret",
						APIVersion: "v1",
					},
					ObjectMeta: metav1.ObjectMeta{
						Name:      "azure-devops-oauth-config",
						Namespace: "eclipse-che",
						Labels: map[string]string{
							"app.kubernetes.io/part-of":   "che.eclipse.org",
							"app.kubernetes.io/component": "oauth-scm-configuration",
						},
						Annotations: map[string]string{
							"che.eclipse.org/oauth-scm-server":    "azure-devops",
							"che.eclipse.org/scm-server-endpoint": "azure-devops_endpoint_1",
						},
					},
				},
			},
			cheCluster: &chev2.CheCluster{
				ObjectMeta: metav1.ObjectMeta{
					Namespace: "eclipse-che",
					Name:      "eclipse-che",
				},
				Spec: chev2.CheClusterSpec{
					Components: chev2.CheClusterComponents{
						CheServer: chev2.CheServer{
							ExtraProperties: map[string]string{
								"CHE_INTEGRATION_BITBUCKET_SERVER__ENDPOINTS":    "bitbucket_endpoint_2",
								"CHE_INTEGRATION_AZURE_DEVOPS_SERVER__ENDPOINTS": "azure-devops_endpoint_2",
							},
						},
					},
				},
			},
			expectedData: map[string]string{
				"CHE_INTEGRATION_BITBUCKET_SERVER__ENDPOINTS":    "bitbucket_endpoint_1,bitbucket_endpoint_2",
				"CHE_INTEGRATION_AZURE_DEVOPS_SERVER__ENDPOINTS": "azure-devops_endpoint_1,azure-devops_endpoint_2",
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			test.StartOn(infrastructure.OpenShiftV4)

			cheCtx := test.NewCheContextBuilder().WithCheCluster(testCase.cheCluster).WithObjects(testCase.initObjects...).Build()
			serverReconciler := NewCheServerReconciler()

			actualData, err := serverReconciler.getConfigMapData(cheCtx)

			assert.Nil(t, err)
			assert.True(t, utils.ContainsEntries(actualData, testCase.expectedData))
		})
	}
}

func TestGetConfigMapDataWithUserClusterRoles(t *testing.T) {
	type testCase struct {
		name                     string
		cheCluster               *chev2.CheCluster
		expectedUserClusterRoles string
	}

	testCases := []testCase{
		{
			name: "Test defaults roles",
			cheCluster: &chev2.CheCluster{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "eclipse-che",
					Namespace: "eclipse-che",
				},
			},
			expectedUserClusterRoles: "eclipse-che-cheworkspaces-clusterrole,eclipse-che-cheworkspaces-devworkspace-clusterrole",
		},
		{
			name: "Test additional roles #1",
			cheCluster: &chev2.CheCluster{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "eclipse-che",
					Namespace: "eclipse-che",
				},
				Spec: chev2.CheClusterSpec{
					Components: chev2.CheClusterComponents{
						CheServer: chev2.CheServer{
							ExtraProperties: map[string]string{
								"CHE_INFRA_KUBERNETES_USER__CLUSTER__ROLES": "eclipse-che-cheworkspaces-clusterrole, test-roles-1, test-roles-2",
							},
						},
					},
				},
			},
			expectedUserClusterRoles: "eclipse-che-cheworkspaces-clusterrole,eclipse-che-cheworkspaces-devworkspace-clusterrole,test-roles-1,test-roles-2",
		},
		{
			name: "Test additional roles #2",
			cheCluster: &chev2.CheCluster{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "eclipse-che",
					Namespace: "eclipse-che",
				},
				Spec: chev2.CheClusterSpec{
					Components: chev2.CheClusterComponents{
						CheServer: chev2.CheServer{
							ExtraProperties: map[string]string{
								"CHE_INFRA_KUBERNETES_USER__CLUSTER__ROLES": "eclipse-che-cheworkspaces-clusterrole, test-roles-1, test-roles-2",
							},
						},
					},
					DevEnvironments: chev2.CheClusterDevEnvironments{
						User: &chev2.UserConfiguration{
							ClusterRoles: []string{
								"test-roles-3",
							},
						},
					},
				},
			},
			expectedUserClusterRoles: "eclipse-che-cheworkspaces-clusterrole,eclipse-che-cheworkspaces-devworkspace-clusterrole,test-roles-1,test-roles-2,test-roles-3",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			test.StartOn(infrastructure.OpenShiftV4)

			cheCtx := test.NewCheContextBuilder().WithCheCluster(testCase.cheCluster).Build()
			serverReconciler := NewCheServerReconciler()

			cheEnv, err := serverReconciler.getConfigMapData(cheCtx)

			assert.NoError(t, err)
			assert.Equal(t, testCase.expectedUserClusterRoles, cheEnv["CHE_INFRA_KUBERNETES_USER__CLUSTER__ROLES"])
		})
	}
}

func TestUpdateAdvancedAuthorizationEnv(t *testing.T) {
	type testCase struct {
		name          string
		cheCluster    *chev2.CheCluster
		expectedData  map[string]string
		errorExpected bool
	}

	testCases := []testCase{
		{
			name: "Test advanced authorization with comma (default) delimiter",
			cheCluster: &chev2.CheCluster{
				ObjectMeta: metav1.ObjectMeta{
					Namespace: "eclipse-che",
					Name:      "eclipse-che",
				},
				Spec: chev2.CheClusterSpec{
					Networking: chev2.CheClusterSpecNetworking{
						Auth: chev2.Auth{
							AdvancedAuthorization: &chev2.AdvancedAuthorization{
								AllowUsers: []string{"user1", "user2"},
							},
						},
					},
				},
			},
			expectedData: map[string]string{
				"CHE_INFRA_KUBERNETES_ADVANCED__AUTHORIZATION_ALLOW__USERS": "user1,user2",
				"CHE_INFRA_KUBERNETES_ADVANCED__AUTHORIZATION_DELIMITER":    ",",
			},
		},
		{
			name: "Test advanced authorization picks alternative delimiter",
			cheCluster: &chev2.CheCluster{
				ObjectMeta: metav1.ObjectMeta{
					Namespace: "eclipse-che",
					Name:      "eclipse-che",
				},
				Spec: chev2.CheClusterSpec{
					Networking: chev2.CheClusterSpecNetworking{
						Auth: chev2.Auth{
							AdvancedAuthorization: &chev2.AdvancedAuthorization{
								AllowUsers:  []string{"user1,a", "user2,b"},
								DenyUsers:   []string{},
								AllowGroups: []string{},
								DenyGroups:  []string{},
							},
						},
					},
				},
			},
			expectedData: map[string]string{
				"CHE_INFRA_KUBERNETES_ADVANCED__AUTHORIZATION_ALLOW__USERS":  "user1,a|user2,b",
				"CHE_INFRA_KUBERNETES_ADVANCED__AUTHORIZATION_DENY__USERS":   "",
				"CHE_INFRA_KUBERNETES_ADVANCED__AUTHORIZATION_ALLOW__GROUPS": "",
				"CHE_INFRA_KUBERNETES_ADVANCED__AUTHORIZATION_DENY__GROUPS":  "",
				"CHE_INFRA_KUBERNETES_ADVANCED__AUTHORIZATION_DELIMITER":     "|",
			},
		},
		{
			name: "Test advanced authorization nil does nothing",
			cheCluster: &chev2.CheCluster{
				ObjectMeta: metav1.ObjectMeta{
					Namespace: "eclipse-che",
					Name:      "eclipse-che",
				},
			},
			expectedData: map[string]string{},
		},
		{
			name: "Test advanced authorization fails when no delimiter available",
			cheCluster: &chev2.CheCluster{
				ObjectMeta: metav1.ObjectMeta{
					Namespace: "eclipse-che",
					Name:      "eclipse-che",
				},
				Spec: chev2.CheClusterSpec{
					Networking: chev2.CheClusterSpecNetworking{
						Auth: chev2.Auth{
							AdvancedAuthorization: &chev2.AdvancedAuthorization{
								AllowUsers:  []string{",|;:#\t"},
								DenyUsers:   []string{},
								AllowGroups: []string{},
								DenyGroups:  []string{},
							},
						},
					},
				},
			},
			errorExpected: true,
		},
		{
			name: "Test advanced authorization picks up configured delimiter",
			cheCluster: &chev2.CheCluster{
				ObjectMeta: metav1.ObjectMeta{
					Namespace: "eclipse-che",
					Name:      "eclipse-che",
				},
				Spec: chev2.CheClusterSpec{
					Components: chev2.CheClusterComponents{
						CheServer: chev2.CheServer{
							ExtraProperties: map[string]string{
								"CHE_INFRA_KUBERNETES_ADVANCED__AUTHORIZATION_DELIMITER": "@",
							},
						},
					},
					Networking: chev2.CheClusterSpecNetworking{
						Auth: chev2.Auth{
							AdvancedAuthorization: &chev2.AdvancedAuthorization{
								AllowUsers:  []string{",|;:#\t", ",|;:#\t"},
								DenyUsers:   []string{},
								AllowGroups: []string{},
								DenyGroups:  []string{},
							},
						},
					},
				},
			},
			expectedData: map[string]string{
				"CHE_INFRA_KUBERNETES_ADVANCED__AUTHORIZATION_ALLOW__USERS": ",|;:#\t@,|;:#\t",
				"CHE_INFRA_KUBERNETES_ADVANCED__AUTHORIZATION_DELIMITER":    "@",
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			test.StartOn(infrastructure.OpenShiftV4)

			cheCtx := test.NewCheContextBuilder().WithCheCluster(testCase.cheCluster).Build()

			serverReconciler := NewCheServerReconciler()
			cheEnv, err := serverReconciler.getConfigMapData(cheCtx)

			if testCase.errorExpected {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)
				for k, v := range testCase.expectedData {
					assert.Equal(t, v, cheEnv[k], "key: %s", k)
				}
			}
		})
	}
}

func TestUpdateOauthTokenRefreshEnv(t *testing.T) {
	type testCase struct {
		name         string
		cheCluster   *chev2.CheCluster
		expectedData map[string]string
	}

	testCases := []testCase{
		{
			name: "Test OAuth token refresh is fully configured",
			cheCluster: &chev2.CheCluster{
				ObjectMeta: metav1.ObjectMeta{
					Namespace: "eclipse-che",
					Name:      "eclipse-che",
				},
				Spec: chev2.CheClusterSpec{
					GitServices: chev2.CheClusterGitServices{
						OauthTokenRefresh: &chev2.OauthTokenRefresh{
							Enabled:   ptr.To(true),
							PeriodSec: ptr.To(int32(300)),
						},
					},
				},
			},
			expectedData: map[string]string{
				"CHE_OAUTH_TOKEN__REFRESH_ENABLED":     "true",
				"CHE_OAUTH_TOKEN__REFRESH_PERIOD__SEC": "300",
			},
		},
		{
			name: "Test OAuth token refresh period defaults when not set",
			cheCluster: &chev2.CheCluster{
				ObjectMeta: metav1.ObjectMeta{
					Namespace: "eclipse-che",
					Name:      "eclipse-che",
				},
				Spec: chev2.CheClusterSpec{
					GitServices: chev2.CheClusterGitServices{
						OauthTokenRefresh: &chev2.OauthTokenRefresh{
							Enabled: ptr.To(true),
						},
					},
				},
			},
			expectedData: map[string]string{
				"CHE_OAUTH_TOKEN__REFRESH_ENABLED":     "true",
				"CHE_OAUTH_TOKEN__REFRESH_PERIOD__SEC": "600",
			},
		},
		{
			name: "Test OAuth token refresh is disabled",
			cheCluster: &chev2.CheCluster{
				ObjectMeta: metav1.ObjectMeta{
					Namespace: "eclipse-che",
					Name:      "eclipse-che",
				},
				Spec: chev2.CheClusterSpec{
					GitServices: chev2.CheClusterGitServices{
						OauthTokenRefresh: &chev2.OauthTokenRefresh{
							Enabled: ptr.To(false),
						},
					},
				},
			},
			expectedData: map[string]string{
				"CHE_OAUTH_TOKEN__REFRESH_ENABLED":     "false",
				"CHE_OAUTH_TOKEN__REFRESH_PERIOD__SEC": "600",
			},
		},
		{
			name: "Test OAuth token refresh defaults when not configured",
			cheCluster: &chev2.CheCluster{
				ObjectMeta: metav1.ObjectMeta{
					Namespace: "eclipse-che",
					Name:      "eclipse-che",
				},
			},
			expectedData: map[string]string{
				"CHE_OAUTH_TOKEN__REFRESH_ENABLED":     "false",
				"CHE_OAUTH_TOKEN__REFRESH_PERIOD__SEC": "600",
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			test.StartOn(infrastructure.OpenShiftV4)

			cheCtx := test.NewCheContextBuilder().WithCheCluster(testCase.cheCluster).Build()

			serverReconciler := NewCheServerReconciler()
			cheEnv, err := serverReconciler.getConfigMapData(cheCtx)

			assert.NoError(t, err)

			for k, v := range testCase.expectedData {
				assert.Equal(t, v, cheEnv[k], "key: %s", k)
			}
		})
	}
}

func TestUpdateAllowedSourcesEnv(t *testing.T) {
	type testCase struct {
		name            string
		cheCluster      *chev2.CheCluster
		expectedPresent bool
		expectedUrls    string
	}

	testCases := []testCase{
		{
			name: "Test allowed sources URLs are propagated",
			cheCluster: &chev2.CheCluster{
				ObjectMeta: metav1.ObjectMeta{
					Namespace: "eclipse-che",
					Name:      "eclipse-che",
				},
				Spec: chev2.CheClusterSpec{
					DevEnvironments: chev2.CheClusterDevEnvironments{
						AllowedSources: &chev2.AllowedSources{
							Urls: []string{"https://example.com/*", "https://github.com/eclipse-che"},
						},
					},
				},
			},
			expectedPresent: true,
			expectedUrls:    "https://example.com/*,https://github.com/eclipse-che",
		},
		{
			name: "Test allowed sources env is not set when URLs are empty",
			cheCluster: &chev2.CheCluster{
				ObjectMeta: metav1.ObjectMeta{
					Namespace: "eclipse-che",
					Name:      "eclipse-che",
				},
				Spec: chev2.CheClusterSpec{
					DevEnvironments: chev2.CheClusterDevEnvironments{
						AllowedSources: &chev2.AllowedSources{},
					},
				},
			},
			expectedPresent: false,
		},
		{
			name: "Test allowed sources env is not set when not configured",
			cheCluster: &chev2.CheCluster{
				ObjectMeta: metav1.ObjectMeta{
					Namespace: "eclipse-che",
					Name:      "eclipse-che",
				},
			},
			expectedPresent: false,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			test.StartOn(infrastructure.OpenShiftV4)

			cheCtx := test.NewCheContextBuilder().WithCheCluster(testCase.cheCluster).Build()

			serverReconciler := NewCheServerReconciler()
			cheEnv, err := serverReconciler.getConfigMapData(cheCtx)

			assert.NoError(t, err)

			if testCase.expectedPresent {
				assert.Equal(t, testCase.expectedUrls, cheEnv["CHE_ALLOWED__SOURCES__URLS"])
			} else {
				assert.NotContains(t, cheEnv, "CHE_ALLOWED__SOURCES__URLS")
			}
		})
	}
}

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

package gateway

import (
	"testing"

	"k8s.io/utils/ptr"

	chev2 "github.com/eclipse-che/che-operator/api/v2"
	"github.com/eclipse-che/che-operator/pkg/common/infrastructure"
	"github.com/eclipse-che/che-operator/pkg/common/test"
	configv1 "github.com/openshift/api/config/v1"
	"github.com/stretchr/testify/assert"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

func TestCookieExpireForOpenShiftOauthProxyConfig(t *testing.T) {
	test.StartOn(infrastructure.OpenShiftV4)

	cheCtx := test.NewCheContextBuilder().WithCheCluster(&chev2.CheCluster{
		ObjectMeta: metav1.ObjectMeta{Name: "eclipse-che", Namespace: "eclipse-che"},
		Spec: chev2.CheClusterSpec{
			Networking: chev2.CheClusterSpecNetworking{
				Auth: chev2.Auth{
					Gateway: chev2.Gateway{
						OAuthProxy: &chev2.OAuthProxy{
							CookieExpireSeconds: ptr.To(int32(3665)),
						},
					},
				},
			}},
	}).WithObjects(newTestOAuthClient()).Build()

	config, err := openshiftOauthProxyConfig(cheCtx, "")
	assert.NoError(t, err)

	assert.Contains(t, config, "cookie_expire = \"1h1m5s\"")
	assert.NotContains(t, config, "login_url =")
}

func TestIdentityProviderNameFromIngressDomain(t *testing.T) {
	test.StartOn(infrastructure.OpenShiftV4)

	ingress := &configv1.Ingress{
		ObjectMeta: metav1.ObjectMeta{Name: "cluster"},
		TypeMeta: metav1.TypeMeta{
			APIVersion: configv1.GroupVersion.String(),
			Kind:       "Ingress",
		},
		Spec: configv1.IngressSpec{
			Domain: "apps.cluster.example.com",
		},
	}

	cheCtx := test.NewCheContextBuilder().WithCheCluster(&chev2.CheCluster{
		ObjectMeta: metav1.ObjectMeta{Name: "eclipse-che", Namespace: "eclipse-che"},
		Spec: chev2.CheClusterSpec{
			Networking: chev2.CheClusterSpecNetworking{
				Auth: chev2.Auth{
					IdentityProviderName: "AzureAD",
				},
			},
		},
	}).WithObjects(newTestOAuthClient(), ingress).Build()

	config, err := openshiftOauthProxyConfig(cheCtx, "")
	assert.NoError(t, err)
	assert.Contains(t, config, `login_url = "https://oauth-openshift.apps.cluster.example.com/oauth/authorize?idp=AzureAD"`)
}

func TestIdentityProviderNameIgnoresCustomCheDomainAndAppsDomain(t *testing.T) {
	test.StartOn(infrastructure.OpenShiftV4)

	ingress := &configv1.Ingress{
		ObjectMeta: metav1.ObjectMeta{Name: "cluster"},
		TypeMeta: metav1.TypeMeta{
			APIVersion: configv1.GroupVersion.String(),
			Kind:       "Ingress",
		},
		Spec: configv1.IngressSpec{
			Domain:     "apps.cluster.example.com",
			AppsDomain: "apps.custom-apps.example.com",
		},
	}

	cheCtx := test.NewCheContextBuilder().WithCheCluster(&chev2.CheCluster{
		ObjectMeta: metav1.ObjectMeta{Name: "eclipse-che", Namespace: "eclipse-che"},
		Spec: chev2.CheClusterSpec{
			Networking: chev2.CheClusterSpecNetworking{
				Domain: "devspaces.example.com",
				Auth: chev2.Auth{
					IdentityProviderName: "AzureAD",
				},
			},
		},
		Status: chev2.CheClusterStatus{
			WorkspaceBaseDomain: "devspaces.example.com",
		},
	}).WithObjects(newTestOAuthClient(), ingress).Build()

	config, err := openshiftOauthProxyConfig(cheCtx, "")
	assert.NoError(t, err)
	assert.Contains(t, config, `login_url = "https://oauth-openshift.apps.cluster.example.com/oauth/authorize?idp=AzureAD"`)
	assert.NotContains(t, config, "oauth-openshift.devspaces.example.com")
	assert.NotContains(t, config, "oauth-openshift.apps.custom-apps.example.com")
}

func TestIdentityProviderNameFromComponentRoute(t *testing.T) {
	test.StartOn(infrastructure.OpenShiftV4)

	ingress := &configv1.Ingress{
		ObjectMeta: metav1.ObjectMeta{Name: "cluster"},
		TypeMeta: metav1.TypeMeta{
			APIVersion: configv1.GroupVersion.String(),
			Kind:       "Ingress",
		},
		Spec: configv1.IngressSpec{
			Domain: "apps.cluster.example.com",
			ComponentRoutes: []configv1.ComponentRouteSpec{
				{
					Namespace: openShiftOAuthRouteNamespace,
					Name:      openShiftOAuthRouteName,
					Hostname:  "oauth.custom.example.com",
				},
			},
		},
	}

	cheCtx := test.NewCheContextBuilder().WithCheCluster(&chev2.CheCluster{
		ObjectMeta: metav1.ObjectMeta{Name: "eclipse-che", Namespace: "eclipse-che"},
		Spec: chev2.CheClusterSpec{
			Networking: chev2.CheClusterSpecNetworking{
				Domain: "devspaces.example.com",
				Auth: chev2.Auth{
					IdentityProviderName: "HTPasswd",
				},
			},
		},
		Status: chev2.CheClusterStatus{
			WorkspaceBaseDomain: "devspaces.example.com",
		},
	}).WithObjects(newTestOAuthClient(), ingress).Build()

	config, err := openshiftOauthProxyConfig(cheCtx, "")
	assert.NoError(t, err)
	assert.Contains(t, config, `login_url = "https://oauth.custom.example.com/oauth/authorize?idp=HTPasswd"`)
	assert.NotContains(t, config, "oauth-openshift.apps.cluster.example.com")
	assert.NotContains(t, config, "oauth-openshift.devspaces.example.com")
}

func TestCookieExpireKubernetesOauthProxyConfig(t *testing.T) {
	test.StartOn(infrastructure.Kubernetes)

	cheCtx := test.NewCheContextBuilder().WithCheCluster(&chev2.CheCluster{
		ObjectMeta: metav1.ObjectMeta{Name: "eclipse-che", Namespace: "eclipse-che"},
		Spec: chev2.CheClusterSpec{
			Networking: chev2.CheClusterSpecNetworking{
				Auth: chev2.Auth{
					Gateway: chev2.Gateway{
						OAuthProxy: &chev2.OAuthProxy{
							CookieExpireSeconds: ptr.To(int32(3665)),
						},
					},
				},
			}},
	}).Build()

	config := kubernetesOauthProxyConfig(cheCtx, "")
	assert.Contains(t, config, "cookie_expire = \"1h1m5s\"")
}

func TestKubernetesOauthProxyConfig(t *testing.T) {
	test.StartOn(infrastructure.Kubernetes)

	cheCtx := test.NewCheContextBuilder().WithCheCluster(
		&chev2.CheCluster{
			ObjectMeta: metav1.ObjectMeta{Name: "eclipse-che", Namespace: "eclipse-che"},
			Spec: chev2.CheClusterSpec{
				Networking: chev2.CheClusterSpecNetworking{
					Auth: chev2.Auth{
						IdentityProviderURL: "http://bla.bla.bla/idp",
						OAuthClientName:     "client name",
						OAuthSecret:         "secret",
					},
				}},
		}).Build()
	cheCtx.CheHost = "che-site.che-domain.com"

	config := kubernetesOauthProxyConfig(cheCtx, "blabol")
	assert.Contains(t, config, "pass_authorization_header = true")
	assert.Contains(t, config, "whitelist_domains = \".che-domain.com\"")
	assert.Contains(t, config, "cookie_domains = \".che-domain.com\"")
	assert.NotContains(t, config, "scope = ")
	assert.NotContains(t, config, "pass_access_token = true")
}

func TestScopeDefinedForKubernetesOauthProxyConfig(t *testing.T) {
	test.StartOn(infrastructure.Kubernetes)

	cheCtx := test.NewCheContextBuilder().WithCheCluster(
		&chev2.CheCluster{
			ObjectMeta: metav1.ObjectMeta{Name: "eclipse-che", Namespace: "eclipse-che"},
			Spec: chev2.CheClusterSpec{
				Networking: chev2.CheClusterSpecNetworking{
					Auth: chev2.Auth{
						IdentityProviderURL: "http://bla.bla.bla/idp",
						OAuthClientName:     "client name",
						OAuthSecret:         "secret",
						OAuthScope:          "scope1 scope2 scope3 scope4 scope5",
					},
				}},
		}).Build()

	config := kubernetesOauthProxyConfig(cheCtx, "blabol")
	assert.Contains(t, config, "scope = \"scope1 scope2 scope3 scope4 scope5\"")
}

func TestAccessTokenDefinedForKubernetesOauthProxyConfig(t *testing.T) {
	test.StartOn(infrastructure.Kubernetes)

	cheCtx := test.NewCheContextBuilder().WithCheCluster(
		&chev2.CheCluster{
			ObjectMeta: metav1.ObjectMeta{Name: "eclipse-che", Namespace: "eclipse-che"},
			Spec: chev2.CheClusterSpec{
				Networking: chev2.CheClusterSpecNetworking{
					Auth: chev2.Auth{
						IdentityProviderURL: "http://bla.bla.bla/idp",
						OAuthClientName:     "client name",
						OAuthSecret:         "secret",
						IdentityToken:       "access_token",
					},
				}},
		}).Build()

	config := kubernetesOauthProxyConfig(cheCtx, "blabol")
	assert.Contains(t, config, "pass_access_token = true")
	assert.NotContains(t, config, "pass_authorization_header = true")
}

// TestResolveOpenShiftOAuthProxyImage_InternalRegistry verifies that the internal registry
// reference is preferred — this works in both connected and disconnected OCP environments.
func TestResolveOpenShiftOAuthProxyImage_InternalRegistry(t *testing.T) {
	test.StartOn(infrastructure.OpenShiftV4)

	internalRegistryBase := "image-registry.openshift-image-registry.svc:5000/openshift/oauth-proxy"
	digest := "sha256:503de130e594b7864ab9b63b910d313b4e17cdd09ddd59323729fa221ba1b39c"
	expectedImage := internalRegistryBase + "@" + digest

	imageStream := &unstructured.Unstructured{}
	imageStream.SetGroupVersionKind(schema.GroupVersionKind{
		Group:   "image.openshift.io",
		Version: "v1",
		Kind:    "ImageStream",
	})
	imageStream.SetName("oauth-proxy")
	imageStream.SetNamespace("openshift")
	_ = unstructured.SetNestedField(imageStream.Object, internalRegistryBase, "status", "dockerImageRepository")
	_ = unstructured.SetNestedSlice(imageStream.Object, []interface{}{
		map[string]interface{}{
			"tag": "v4.4",
			"items": []interface{}{
				map[string]interface{}{
					"image":                digest,
					"dockerImageReference": "quay.io/openshift-release-dev/ocp-v4.0-art-dev@" + digest,
				},
			},
		},
	}, "status", "tags")

	cheCtx := test.NewCheContextBuilder().WithObjects(imageStream).Build()

	resolved := resolveOpenShiftOAuthProxyImageFromImageStream(cheCtx)
	assert.Equal(t, expectedImage, resolved)
}

// TestResolveOpenShiftOAuthProxyImage_NoInternalRegistry verifies that an empty string is
// returned when the internal registry path is absent, to avoid returning a public image
// that would fail to pull in disconnected environments.
func TestResolveOpenShiftOAuthProxyImage_NoInternalRegistry(t *testing.T) {
	test.StartOn(infrastructure.OpenShiftV4)

	imageStream := &unstructured.Unstructured{}
	imageStream.SetGroupVersionKind(schema.GroupVersionKind{
		Group:   "image.openshift.io",
		Version: "v1",
		Kind:    "ImageStream",
	})
	imageStream.SetName("oauth-proxy")
	imageStream.SetNamespace("openshift")
	_ = unstructured.SetNestedSlice(imageStream.Object, []interface{}{
		map[string]interface{}{
			"tag": "v4.4",
			"items": []interface{}{
				map[string]interface{}{
					"dockerImageReference": "quay.io/openshift-release-dev/ocp-v4.0-art-dev@sha256:503de130e594b7864ab9b63b910d313b4e17cdd09ddd59323729fa221ba1b39c",
				},
			},
		},
	}, "status", "tags")

	cheCtx := test.NewCheContextBuilder().WithObjects(imageStream).Build()

	resolved := resolveOpenShiftOAuthProxyImageFromImageStream(cheCtx)
	assert.Equal(t, "", resolved)
}

// TestResolveOpenShiftOAuthProxyImage_ImageStreamAbsent verifies that an empty string
// is returned when the ImageStream is not present so the caller falls back to the default.
func TestResolveOpenShiftOAuthProxyImage_ImageStreamAbsent(t *testing.T) {
	test.StartOn(infrastructure.OpenShiftV4)

	cheCtx := test.NewCheContextBuilder().Build()

	resolved := resolveOpenShiftOAuthProxyImageFromImageStream(cheCtx)
	assert.Equal(t, "", resolved)
}

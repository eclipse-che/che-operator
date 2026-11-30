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
	"fmt"
	"strings"
	"sync"

	"github.com/eclipse-che/che-operator/pkg/common/infrastructure"
	identityprovider "github.com/eclipse-che/che-operator/pkg/deploy/identity-provider"
	"github.com/sirupsen/logrus"
	"k8s.io/apimachinery/pkg/util/intstr"

	"k8s.io/apimachinery/pkg/api/resource"

	chev2 "github.com/eclipse-che/che-operator/api/v2"
	"github.com/eclipse-che/che-operator/pkg/common/chetypes"
	"github.com/eclipse-che/che-operator/pkg/common/constants"
	defaults "github.com/eclipse-che/che-operator/pkg/common/operator-defaults"
	"github.com/eclipse-che/che-operator/pkg/common/utils"
	"github.com/eclipse-che/che-operator/pkg/deploy"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
)

var oauthProxyImageCache struct {
	sync.Mutex
	image string
}

func getGatewayOauthProxyConfigSpec(cheCtx *chetypes.CheContext, cookieSecret string) corev1.ConfigMap {
	var config string
	if infrastructure.IsOpenShiftOAuthEnabled() {
		config = openshiftOauthProxyConfig(cheCtx, cookieSecret)
	} else {
		config = kubernetesOauthProxyConfig(cheCtx, cookieSecret)
	}
	return corev1.ConfigMap{
		TypeMeta: metav1.TypeMeta{
			APIVersion: corev1.SchemeGroupVersion.String(),
			Kind:       "ConfigMap",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:      "che-gateway-config-oauth-proxy",
			Namespace: cheCtx.CheCluster.Namespace,
			Labels:    deploy.GetLabels(GatewayServiceName),
		},
		Data: map[string]string{
			"oauth-proxy.cfg": config,
		},
	}
}

func openshiftOauthProxyConfig(cheCtx *chetypes.CheContext, cookieSecret string) string {
	oauthSecret := ""
	oauthClientName := ""

	oauthClient, _ := identityprovider.GetOAuthClient(cheCtx)
	if oauthClient == nil {
		logrus.Error("oauth client not found")
	} else {
		oauthSecret = oauthClient.Secret
		oauthClientName = oauthClient.Name
	}
	return fmt.Sprintf(`
http_address = ":%d"
https_address = ""
provider = "openshift"
redirect_url = "https://%s/oauth/callback"
upstreams = [
	"http://127.0.0.1:8081/"
]
client_id = "%s"
client_secret = "%s"
scope = "%s"
openshift_service_account = "%s"
cookie_secret = "%s"
cookie_expire = "%s"
email_domains = "*"
cookie_httponly = false
pass_access_token = true
skip_provider_button = false
%s
`, GatewayServicePort,
		cheCtx.CheHost,
		oauthClientName,
		oauthSecret,
		utils.ValueOrDef(cheCtx.CheCluster.Spec.Networking.Auth.OAuthScope, constants.OpenShiftOAuthScope),
		GatewayServiceName,
		cookieSecret,
		cookieExpireAsString(cheCtx.CheCluster),
		skipAuthConfig(cheCtx.CheCluster))
}

func kubernetesOauthProxyConfig(cheCtx *chetypes.CheContext, cookieSecret string) string {
	return fmt.Sprintf(`
proxy_prefix = "/oauth"
http_address = ":%d"
https_address = ""
provider = "oidc"
redirect_url = "https://%s/oauth/callback"
oidc_issuer_url = "%s"
insecure_oidc_skip_issuer_verification = true
ssl_insecure_skip_verify = true
upstreams = [
	"http://127.0.0.1:8081/"
]
client_id = "%s"
client_secret = "%s"
cookie_secret = "%s"
cookie_expire = "%s"
email_domains = "*"
cookie_httponly = false
skip_provider_button = true
whitelist_domains = "%s"
cookie_domains = "%s"
%s
%s
%s
`, GatewayServicePort,
		cheCtx.CheHost,
		cheCtx.Authentication.IssuerURL,
		cheCtx.Authentication.ClientId,
		string(cheCtx.Authentication.ClientSecret),
		cookieSecret,
		cookieExpireAsString(cheCtx.CheCluster),
		utils.Whitelist(cheCtx.CheHost),
		utils.Whitelist(cheCtx.CheHost),
		skipAuthConfig(cheCtx.CheCluster),
		identityTokenConfig(cheCtx.CheCluster),
		oauthScopeConfig(cheCtx.CheCluster))
}

func skipAuthConfig(instance *chev2.CheCluster) string {
	var skipAuthPaths []string
	if !instance.IsInternalPluginRegistryDisabled() {
		skipAuthPaths = append(skipAuthPaths, "^/"+constants.PluginRegistryName)
	}
	if instance.IsInternalOpenVSXRegistryEnabled() {
		skipAuthPaths = append(skipAuthPaths, "^/"+constants.OpenVSXServerGatewayPath)
	}
	skipAuthPaths = append(skipAuthPaths, "^/$")
	skipAuthPaths = append(skipAuthPaths, "/healthz$")
	skipAuthPaths = append(skipAuthPaths, "^/dashboard/static/preload")
	skipAuthPaths = append(skipAuthPaths, fmt.Sprintf("^%s$", defaults.GetConsoleLinkImage()))
	if len(skipAuthPaths) > 0 {
		propName := "skip_auth_routes"
		if infrastructure.IsOpenShiftOAuthEnabled() {
			propName = "skip_auth_regex"
		}
		return fmt.Sprintf("%s = \"%s\"", propName, strings.Join(skipAuthPaths, "|"))
	}
	return ""
}

func identityTokenConfig(instance *chev2.CheCluster) string {
	if instance.IsAccessTokenConfigured() {
		// pass OAuth access_token to upstream via X-Forwarded-Access-Token header
		return "pass_access_token = true"
	}
	// pass OIDC IDToken to upstream via Authorization Bearer header
	return "pass_authorization_header = true"
}

func oauthScopeConfig(instance *chev2.CheCluster) string {
	scope := instance.Spec.Networking.Auth.OAuthScope
	if len(scope) > 1 {
		return fmt.Sprintf("scope = \"%s\"", scope)
	}
	return ""
}

func GetOpenShiftOAuthProxyImage(cheCtx *chetypes.CheContext) string {
	if cheCtx.CheCluster.IsCheFlavor() && cheCtx.CheCluster.IsOAuthProxyImageResolutionFromImageStreamEnabled() {
		if image := resolveOpenShiftOAuthProxyImageFromImageStream(cheCtx); image != "" {
			return image
		}
	}

	return defaults.GetGatewayOpenShiftAuthenticationSidecarImage(cheCtx.CheCluster)
}

// resolveOpenShiftOAuthProxyImageFromImageStream resolves the oauth-proxy image from the cluster's own
// openshift/oauth-proxy ImageStream. Returns empty string when unavailable.
// A successful resolution is cached to avoid querying the API on every reconcile.
func resolveOpenShiftOAuthProxyImageFromImageStream(cheCtx *chetypes.CheContext) string {
	oauthProxyImageCache.Lock()
	cached := oauthProxyImageCache.image
	oauthProxyImageCache.Unlock()

	if cached != "" {
		return cached
	}

	image := fetchOpenShiftOAuthProxyImageFromImageStream(cheCtx)
	if image == "" {
		// Do not cache failures: the ImageStream may become available later.
		return ""
	}

	oauthProxyImageCache.Lock()
	defer oauthProxyImageCache.Unlock()
	oauthProxyImageCache.image = image

	return image
}

func fetchOpenShiftOAuthProxyImageFromImageStream(cheCtx *chetypes.CheContext) string {
	imageStream := &unstructured.Unstructured{}
	imageStream.SetGroupVersionKind(schema.GroupVersionKind{
		Group:   "image.openshift.io",
		Version: "v1",
		Kind:    "ImageStream",
	})

	if err := cheCtx.ClusterAPI.NonCachingClient.Get(
		cheCtx.Context,
		types.NamespacedName{Name: "oauth-proxy", Namespace: "openshift"},
		imageStream,
	); err != nil {
		logrus.Warnf("Failed to resolve oauth-proxy image from cluster release payload, using default: %v", err)
		return ""
	}

	// Use the internal registry path — accessible in all OCP clusters including disconnected ones.
	internalRegistry, _, _ := unstructured.NestedString(imageStream.Object, "status", "dockerImageRepository")

	tags, _, _ := unstructured.NestedSlice(imageStream.Object, "status", "tags")
	for _, tag := range tags {
		tagMap, ok := tag.(map[string]interface{})
		if !ok {
			continue
		}
		items, _, _ := unstructured.NestedSlice(tagMap, "items")
		if len(items) == 0 {
			continue
		}
		firstItem, ok := items[0].(map[string]interface{})
		if !ok {
			continue
		}
		// Use internal registry reference — works in both connected and disconnected environments.
		// Do not fall back to dockerImageReference (public image) as it breaks disconnected clusters.
		digest, _, _ := unstructured.NestedString(firstItem, "image")
		if internalRegistry != "" && digest != "" {
			ref := internalRegistry + "@" + digest
			logrus.Infof("Resolved oauth-proxy image from cluster release payload: %s", ref)
			return ref
		}
	}

	logrus.Warn("openshift/oauth-proxy ImageStream found but contains no image reference, using default")
	return ""
}

func getOauthProxyContainerSpec(cheCtx *chetypes.CheContext) corev1.Container {
	// append env var with ConfigMap revision to restore pod automatically when config has been changed
	cm := &corev1.ConfigMap{}
	exists, _ := cheCtx.ClusterAPI.ClientWrapper.GetIgnoreNotFound(
		cheCtx.Context,
		types.NamespacedName{Name: "che-gateway-config-oauth-proxy", Namespace: cheCtx.CheCluster.Namespace},
		cm,
	)
	configMapRevision := map[bool]string{true: cm.GetResourceVersion(), false: ""}[exists]

	var image, probePath string
	var args = []string{"--config=/etc/oauth-proxy/oauth-proxy.cfg"}
	if infrastructure.IsOpenShiftOAuthEnabled() {
		image = GetOpenShiftOAuthProxyImage(cheCtx)
		probePath = "/oauth/healthz"
	} else {
		image = defaults.GetGatewayKubernetesAuthenticationSidecarImage(cheCtx.CheCluster)
		probePath = "/ping"
		args = append(args, "--ping-path=/ping", "--exclude-logging-path=/ping")
	}

	env := []corev1.EnvVar{
		{
			Name:  "CM_REVISION",
			Value: configMapRevision,
		},
	}
	env = append(env, cheCtx.Proxy.AsEnvVars()...)

	return corev1.Container{
		Name:            "oauth-proxy",
		Image:           image,
		ImagePullPolicy: corev1.PullIfNotPresent,
		Args:            args,
		VolumeMounts: []corev1.VolumeMount{
			{
				Name:      "oauth-proxy-config",
				MountPath: "/etc/oauth-proxy",
			},
		},
		Resources: corev1.ResourceRequirements{
			Limits: corev1.ResourceList{
				corev1.ResourceMemory: resource.MustParse("512Mi"),
				corev1.ResourceCPU:    resource.MustParse("0.5"),
			},
			Requests: corev1.ResourceList{
				corev1.ResourceMemory: resource.MustParse("64Mi"),
				corev1.ResourceCPU:    resource.MustParse("0.1"),
			},
		},
		Ports: []corev1.ContainerPort{
			{ContainerPort: GatewayServicePort, Protocol: "TCP"},
		},
		Env: env,
		ReadinessProbe: &corev1.Probe{
			ProbeHandler: corev1.ProbeHandler{
				HTTPGet: &corev1.HTTPGetAction{
					Path: probePath,
					Port: intstr.IntOrString{
						Type:   intstr.Int,
						IntVal: int32(8080),
					},
					Scheme: corev1.URISchemeHTTP,
				},
			},
			InitialDelaySeconds: 5,
			TimeoutSeconds:      5,
			PeriodSeconds:       5,
			SuccessThreshold:    1,
			FailureThreshold:    5,
		},
		LivenessProbe: &corev1.Probe{
			ProbeHandler: corev1.ProbeHandler{
				HTTPGet: &corev1.HTTPGetAction{
					Path: probePath,
					Port: intstr.IntOrString{
						Type:   intstr.Int,
						IntVal: int32(8080),
					},
					Scheme: corev1.URISchemeHTTP,
				},
			},
			InitialDelaySeconds: 15,
			TimeoutSeconds:      5,
			PeriodSeconds:       5,
			SuccessThreshold:    1,
			FailureThreshold:    5,
		},
	}
}

func getOauthProxyConfigVolume() corev1.Volume {
	return corev1.Volume{
		Name: "oauth-proxy-config",
		VolumeSource: corev1.VolumeSource{
			ConfigMap: &corev1.ConfigMapVolumeSource{
				LocalObjectReference: corev1.LocalObjectReference{
					Name: "che-gateway-config-oauth-proxy",
				},
			},
		},
	}
}

func cookieExpireAsString(cheCluster *chev2.CheCluster) string {
	cookieExpire := constants.DefaultOAuthProxyCookieExpireSeconds
	if cheCluster.Spec.Networking.Auth.Gateway.OAuthProxy != nil && cheCluster.Spec.Networking.Auth.Gateway.OAuthProxy.CookieExpireSeconds != nil {
		cookieExpire = *cheCluster.Spec.Networking.Auth.Gateway.OAuthProxy.CookieExpireSeconds
	}

	return fmt.Sprintf("%dh%dm%ds", cookieExpire/3600, cookieExpire%3600/60, cookieExpire%60)
}

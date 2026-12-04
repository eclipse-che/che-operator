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
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/eclipse-che/che-operator/pkg/common/chetypes"
	"github.com/eclipse-che/che-operator/pkg/common/constants"
	"github.com/eclipse-che/che-operator/pkg/common/diffs"
	"github.com/eclipse-che/che-operator/pkg/common/infrastructure"
	defaults "github.com/eclipse-che/che-operator/pkg/common/operator-defaults"
	"github.com/eclipse-che/che-operator/pkg/common/utils"
	"github.com/eclipse-che/che-operator/pkg/deploy"
	"github.com/eclipse-che/che-operator/pkg/provision/clientwrapper"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
)

type CheConfigMap struct {
	JavaOpts                            string `json:"JAVA_OPTS"`
	CheHost                             string `json:"CHE_HOST"`
	ChePort                             string `json:"CHE_PORT"`
	CheDebugServer                      string `json:"CHE_DEBUG_SERVER"`
	CheLogLevel                         string `json:"CHE_LOG_LEVEL"`
	CheMetricsEnabled                   string `json:"CHE_METRICS_ENABLED"`
	CheInfrastructure                   string `json:"CHE_INFRASTRUCTURE_ACTIVE"`
	UserClusterRoles                    string `json:"CHE_INFRA_KUBERNETES_USER__CLUSTER__ROLES"`
	NamespaceDefault                    string `json:"CHE_INFRA_KUBERNETES_NAMESPACE_DEFAULT"`
	NamespaceCreationAllowed            string `json:"CHE_INFRA_KUBERNETES_NAMESPACE_CREATION__ALLOWED"`
	Http2Disable                        string `json:"HTTP2_DISABLE"`
	KubernetesLabels                    string `json:"KUBERNETES_LABELS"`
	OpenShiftOAuthEnabled               string `json:"CHE_INFRA_OPENSHIFT_OAUTH__ENABLED"`
	OpenShiftCreateKubernetesNamespaces string `json:"CHE_INFRA_OPENSHIFT__KUBERNETES_NAMESPACES_CREATION"`
	// TODO remove when keycloak codebase is removed from che-server component
	CheOIDCAuthServerUrl string `json:"CHE_OIDC_AUTH__SERVER__URL,omitempty"`
}

func (s *CheServerReconciler) syncConfigMap(cheCtx *chetypes.CheContext) (bool, error) {
	data, err := s.getConfigMapData(cheCtx)
	if err != nil {
		return false, err
	}

	cm := &corev1.ConfigMap{
		TypeMeta: metav1.TypeMeta{
			Kind:       "ConfigMap",
			APIVersion: "v1",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:      configMapName,
			Namespace: cheCtx.CheCluster.Namespace,
			Labels:    deploy.GetLabels(getComponentName()),
		},
		Data: data,
	}

	if err := controllerutil.SetControllerReference(cheCtx.CheCluster, cm, cheCtx.ClusterAPI.Scheme); err != nil {
		return false, err
	}

	err = cheCtx.ClusterAPI.ClientWrapper.Sync(
		context.TODO(),
		cm,
		&clientwrapper.SyncOptions{DiffOpts: diffs.ConfigMapEnsureLabels},
	)

	return err == nil, err
}

func (s *CheServerReconciler) getConfigMapRevision(cheCtx *chetypes.CheContext) (string, error) {
	cm := &corev1.ConfigMap{}

	if exist, err := cheCtx.ClusterAPI.ClientWrapper.GetIgnoreNotFound(
		context.TODO(),
		types.NamespacedName{
			Namespace: cheCtx.CheCluster.Namespace,
			Name:      configMapName,
		},
		cm,
	); !exist {
		return "", err
	}

	return cm.ResourceVersion, nil
}

func (s *CheServerReconciler) getConfigMapData(cheCtx *chetypes.CheContext) (cheEnv map[string]string, err error) {
	var cheInfrastructure string
	if infrastructure.IsOpenShift() {
		cheInfrastructure = "openshift"
	} else {
		cheInfrastructure = "kubernetes"
	}

	javaOpts := constants.DefaultJavaOpts + cheCtx.Proxy.AsJavaOpts()

	cheLogLevel := utils.ValueOrDef(
		cheCtx.CheCluster.Spec.Components.CheServer.LogLevel,
		constants.DefaultServerLogLevel,
	)

	cheDebugServer := strconv.FormatBool(
		ptr.Deref(
			cheCtx.CheCluster.Spec.Components.CheServer.Debug,
			constants.DefaultServerDebug,
		))

	chePort := strconv.Itoa(int(constants.DefaultServerPort))
	cheMetricsEnabled := strconv.FormatBool(cheCtx.CheCluster.Spec.Components.Metrics.Enable)

	namespaceDefault := cheCtx.CheCluster.GetDefaultNamespace()
	namespaceCreationAllowed := strconv.FormatBool(
		ptr.Deref(
			cheCtx.CheCluster.Spec.DevEnvironments.DefaultNamespace.AutoProvision,
			constants.DefaultAutoProvision,
		))

	kubernetesLabels := labels.FormatLabels(deploy.GetLabels(defaults.GetCheFlavor()))

	openShiftCreateKubernetesNamespaces := strconv.FormatBool(
		ptr.Deref(
			cheCtx.CheCluster.Spec.DevEnvironments.DefaultNamespace.CreateKubernetesNamespaces,
			constants.OpenShiftCreateKubernetesNamespaces,
		),
	)

	data := &CheConfigMap{
		JavaOpts:                            javaOpts,
		CheHost:                             cheCtx.CheHost,
		ChePort:                             chePort,
		CheDebugServer:                      cheDebugServer,
		CheLogLevel:                         cheLogLevel,
		CheMetricsEnabled:                   cheMetricsEnabled,
		CheInfrastructure:                   cheInfrastructure,
		CheOIDCAuthServerUrl:                cheCtx.Authentication.IssuerURL,
		NamespaceDefault:                    namespaceDefault,
		NamespaceCreationAllowed:            namespaceCreationAllowed,
		KubernetesLabels:                    kubernetesLabels,
		OpenShiftOAuthEnabled:               strconv.FormatBool(infrastructure.IsOpenShiftOAuthEnabled()),
		OpenShiftCreateKubernetesNamespaces: openShiftCreateKubernetesNamespaces,
		// Disable HTTP2 protocol.
		// Fix issue with creating config maps on the cluster https://issues.redhat.com/browse/CRW-2677
		// The root cause is in the HTTP2 protocol support of the okttp3 library that is used by fabric8.kubernetes-client that is used by che-server
		// In the past, when che-server used Java 8, HTTP1 protocol was used. Now che-sever uses Java 11
		Http2Disable: strconv.FormatBool(true),
	}

	out, err := json.Marshal(data)
	if err != nil {
		return nil, err

	}

	err = json.Unmarshal(out, &cheEnv)
	if err != nil {
		return nil, err
	}

	// override envs by extra properties
	maps.Copy(cheEnv, cheCtx.CheCluster.Spec.Components.CheServer.ExtraProperties)

	// Updates `CHE_INFRA_KUBERNETES_ADVANCED__AUTHORIZATION__<...>`
	if err := s.updateAdvancedAuthorizationEnv(cheCtx, cheEnv); err != nil {
		return nil, err
	}

	// Updates `CHE_INFRA_KUBERNETES_USER__CLUSTER__ROLES`
	s.updateUserClusterRoleEnv(cheCtx, cheEnv)

	// Update `CHE_INTEGRATION_<...>_SERVER__ENDPOINTS`
	if err := s.updateServerEndpointsEnv(cheCtx, cheEnv); err != nil {
		return nil, err
	}

	// Updates `CHE_OAUTH_TOKEN__REFRESH_<...>`
	s.updateOauthTokenRefreshEnv(cheCtx, cheEnv)

	// Updates `CHE_ALLOWED__SOURCES__URLS`
	s.updateAllowedSourcesEnv(cheCtx, cheEnv)

	if infrastructure.IsOpenShiftExternalAuth() {
		s.updateOIDCClaimMappings(cheCtx, cheEnv)
	}

	return cheEnv, nil
}

func (s *CheServerReconciler) updateAdvancedAuthorizationEnv(cheCtx *chetypes.CheContext, cheEnv map[string]string) error {
	if cheCtx.CheCluster.Spec.Networking.Auth.AdvancedAuthorization != nil {
		delimiter := cheEnv["CHE_INFRA_KUBERNETES_ADVANCED__AUTHORIZATION_DELIMITER"]
		if delimiter == "" {
			allFields := strings.Join(cheCtx.CheCluster.Spec.Networking.Auth.AdvancedAuthorization.AllowUsers, "") +
				strings.Join(cheCtx.CheCluster.Spec.Networking.Auth.AdvancedAuthorization.DenyUsers, "") +
				strings.Join(cheCtx.CheCluster.Spec.Networking.Auth.AdvancedAuthorization.AllowGroups, "") +
				strings.Join(cheCtx.CheCluster.Spec.Networking.Auth.AdvancedAuthorization.DenyGroups, "")

			delimiter = utils.FindAvailableDelimiter(allFields)
		}

		if delimiter == "" {
			return fmt.Errorf("failed to find an available delimiter for advanced authorization values")
		}

		cheEnv["CHE_INFRA_KUBERNETES_ADVANCED__AUTHORIZATION_ALLOW__USERS"] = strings.Join(
			cheCtx.CheCluster.Spec.Networking.Auth.AdvancedAuthorization.AllowUsers,
			delimiter,
		)
		cheEnv["CHE_INFRA_KUBERNETES_ADVANCED__AUTHORIZATION_DENY__USERS"] = strings.Join(
			cheCtx.CheCluster.Spec.Networking.Auth.AdvancedAuthorization.DenyUsers,
			delimiter,
		)
		cheEnv["CHE_INFRA_KUBERNETES_ADVANCED__AUTHORIZATION_ALLOW__GROUPS"] = strings.Join(
			cheCtx.CheCluster.Spec.Networking.Auth.AdvancedAuthorization.AllowGroups,
			delimiter,
		)
		cheEnv["CHE_INFRA_KUBERNETES_ADVANCED__AUTHORIZATION_DENY__GROUPS"] = strings.Join(
			cheCtx.CheCluster.Spec.Networking.Auth.AdvancedAuthorization.DenyGroups,
			delimiter,
		)

		cheEnv["CHE_INFRA_KUBERNETES_ADVANCED__AUTHORIZATION_DELIMITER"] = delimiter
	}

	return nil
}

func (s *CheServerReconciler) updateUserClusterRoleEnv(cheCtx *chetypes.CheContext, cheEnv map[string]string) {
	userClusterRolesSet := map[string]bool{}

	for _, role := range s.getDefaultUserClusterRoles(cheCtx) {
		userClusterRolesSet[role] = true
	}

	for _, role := range strings.Split(cheEnv["CHE_INFRA_KUBERNETES_USER__CLUSTER__ROLES"], ",") {
		role = strings.TrimSpace(role)
		if role != "" {
			userClusterRolesSet[role] = true
		}
	}

	if cheCtx.CheCluster.Spec.DevEnvironments.User != nil {
		for _, role := range cheCtx.CheCluster.Spec.DevEnvironments.User.ClusterRoles {
			role = strings.TrimSpace(role)
			if role != "" {
				userClusterRolesSet[role] = true
			}
		}
	}

	userClusterRoles := slices.Collect(maps.Keys(userClusterRolesSet))
	sort.Strings(userClusterRoles)

	cheEnv["CHE_INFRA_KUBERNETES_USER__CLUSTER__ROLES"] = strings.Join(userClusterRoles, ",")
}

func (s *CheServerReconciler) updateServerEndpointsEnv(cheCtx *chetypes.CheContext, cheEnv map[string]string) error {
	// https://github.com/eclipse-che/che-operator/pull/1250
	oAuthProviders := []string{constants.BitbucketOAuth, constants.AzureDevOpsOAuth}

	for _, oauthProvider := range oAuthProviders {
		secret, err := getOAuthConfigSecret(cheCtx, oauthProvider)
		if err != nil {
			return err
		} else if secret == nil {
			continue
		}

		envName := fmt.Sprintf(
			"CHE_INTEGRATION_%s_SERVER__ENDPOINTS",
			strings.ReplaceAll(
				strings.ToUpper(oauthProvider),
				"-",
				"_",
			),
		)

		// make endpoints uniq and sorted
		endpointsSet := map[string]bool{}

		for _, endpointsStr := range []string{
			secret.Annotations[constants.CheEclipseOrgScmServerEndpoint],
			cheEnv[envName],
		} {
			for _, endpoint := range strings.Split(endpointsStr, ",") {
				endpoint = strings.TrimSpace(endpoint)
				if endpoint != "" {
					endpointsSet[endpoint] = true
				}
			}
		}

		endpoints := slices.Collect(maps.Keys(endpointsSet))
		sort.Strings(endpoints)

		cheEnv[envName] = strings.Join(endpoints, ",")
	}

	return nil
}

// updateOauthTokenRefreshEnv propagates `spec.gitServices.oauthTokenRefresh` to the Che server
// as the `che.oauth.token_refresh.<...>` properties. Fields that are not set fall back to the
// operator defaults, so that the properties are always present in the ConfigMap.
func (s *CheServerReconciler) updateOauthTokenRefreshEnv(cheCtx *chetypes.CheContext, cheEnv map[string]string) {
	enabled := constants.DefaultOauthTokenRefreshEnabled
	periodSec := constants.DefaultOauthTokenRefreshPeriodSec

	if oauthTokenRefresh := cheCtx.CheCluster.Spec.GitServices.OauthTokenRefresh; oauthTokenRefresh != nil {
		if oauthTokenRefresh.Enabled != nil {
			enabled = *oauthTokenRefresh.Enabled
		}

		if oauthTokenRefresh.PeriodSec != nil {
			periodSec = *oauthTokenRefresh.PeriodSec
		}
	}

	cheEnv["CHE_OAUTH_TOKEN__REFRESH_ENABLED"] = strconv.FormatBool(enabled)
	cheEnv["CHE_OAUTH_TOKEN__REFRESH_PERIOD__SEC"] = strconv.FormatInt(int64(periodSec), 10)
}

// updateAllowedSourcesEnv propagates `spec.devEnvironments.allowedSources.urls` to the Che server
// as the `che.allowed_sources_urls` property. The property is left untouched when no URL is configured,
// so that the Che server default applies.
func (s *CheServerReconciler) updateAllowedSourcesEnv(cheCtx *chetypes.CheContext, cheEnv map[string]string) {
	if cheCtx.CheCluster.Spec.DevEnvironments.AllowedSources == nil {
		return
	}

	urls := cheCtx.CheCluster.Spec.DevEnvironments.AllowedSources.Urls
	if len(urls) == 0 {
		return
	}

	cheEnv["CHE_ALLOWED__SOURCES__URLS"] = strings.Join(urls, ",")
}

func (s *CheServerReconciler) updateOIDCClaimMappings(cheCtx *chetypes.CheContext, cheEnv map[string]string) {
	cheEnv["CHE_OIDC_GROUPS__CLAIM"] = cheCtx.Authentication.GroupsClaim
	cheEnv["CHE_OIDC_GROUPS__PREFIX"] = cheCtx.Authentication.GroupsPrefix
	cheEnv["CHE_OIDC_USERNAME__CLAIM"] = cheCtx.Authentication.UsernameClaim
	cheEnv["CHE_OIDC_USERNAME__PREFIX"] = cheCtx.Authentication.UsernamePrefix
}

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

package solver

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	dw "github.com/devfile/api/v2/pkg/apis/workspaces/v1alpha2"
	dwo "github.com/devfile/devworkspace-operator/apis/controller/v1alpha1"
	"github.com/devfile/devworkspace-operator/controllers/controller/devworkspacerouting/solvers"
	dwocommon "github.com/devfile/devworkspace-operator/pkg/common"
	dwconstants "github.com/devfile/devworkspace-operator/pkg/constants"
	chev2 "github.com/eclipse-che/che-operator/api/v2"
	dwdefaults "github.com/eclipse-che/che-operator/controllers/devworkspace/defaults"
	"github.com/eclipse-che/che-operator/pkg/common/chetypes"
	"github.com/eclipse-che/che-operator/pkg/common/constants"
	"github.com/eclipse-che/che-operator/pkg/common/infrastructure"
	operatordefaults "github.com/eclipse-che/che-operator/pkg/common/operator-defaults"
	"github.com/eclipse-che/che-operator/pkg/common/utils"
	"github.com/eclipse-che/che-operator/pkg/deploy/gateway"
	"github.com/eclipse-che/che-operator/pkg/provision/resources"
	routev1 "github.com/openshift/api/route/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
)

const (
	// oauthProxyPortAttributeName is the endpoint attribute overriding the port the oauth-proxy
	// sidecar listens on. When unset, the sidecar listens on the defaultOAuthProxyPort.
	oauthProxyPortAttributeName = "oauthProxyPort"

	// defaultOAuthProxyPort is the port the oauth-proxy sidecar listens on when the endpoint
	// does not set the oauthProxyPort attribute.
	defaultOAuthProxyPort = 4180

	oauthProxyContainerName         = "oauth-proxy"
	oauthProxyVolumeName            = "oauth-client-token"
	oauthProxyClientSecretMountPath = "/var/run/oauth-client"
	oauthProxyClientSecretFile      = "token"

	oauthProxyServiceAccountPrefix = "oauth-proxy-"

	oauthRedirectReferenceAnnotationPrefix = "serviceaccounts.openshift.io/oauth-redirectreference."

	oauthProxyMemoryLimit   = "128Mi"
	oauthProxyCPULimit      = "100m"
	oauthProxyMemoryRequest = "32Mi"
	oauthProxyCPURequest    = "20m"
)

// provisionOAuthProxyPodAdditions adds the oauth-proxy sidecar to the workspace pod. It listens
// on oauthProxyPort and forwards authenticated requests to the application on upstreamPort
// using upstreamProtocol. All of them must have been resolved and validated by resolveOAuthProxyPorts.
func (c *CheRoutingSolver) provisionOAuthProxyPodAdditions(
	cheCtx *chetypes.CheContext,
	objs *solvers.RoutingObjects,
	routing *dwo.DevWorkspaceRouting,
	oauthProxyPort int32,
	upstreamPort int32,
) error {
	image := gateway.GetOpenShiftOAuthProxyImage(cheCtx)

	scope := "user:info user:check-access"
	cookieExpire := (time.Duration(constants.DefaultOAuthProxyCookieExpireSeconds) * time.Second).String()
	args := fmt.Sprintf(`COOKIE_SECRET=$(openssl rand -base64 32) && \
OPENSHIFT_SAR="{\"namespace\":\"%s\",\"verb\":\"get\",\"resourceAPIGroup\":\"workspace.devfile.io\",\"resource\":\"devworkspaces\"}" && \
/usr/bin/oauth-proxy \
  --http-address=:%d \
  --provider=openshift \
  --https-address= \
  --upstream=http://127.0.0.1:%d \
  --cookie-secret=${COOKIE_SECRET} \
  --cookie-secure=true \
  --pass-basic-auth=false \
  --skip-provider-button=true \
  --client-id='%s' \
  --client-secret-file='%s/%s' \
  --scope='%s' \
  --email-domain='*' \
  --cookie-expire='%s' \
  --openshift-ca=/etc/pki/tls/cert.pem \
  --openshift-ca=/var/run/secrets/kubernetes.io/serviceaccount/ca.crt \
  --openshift-sar="${OPENSHIFT_SAR}"`,
		routing.Namespace,
		oauthProxyPort,
		upstreamPort,
		"system:serviceaccount:"+routing.Namespace+":"+getOAuthProxyServiceAccountName(routing),
		oauthProxyClientSecretMountPath,
		oauthProxyClientSecretFile,
		scope,
		cookieExpire,
	)

	oauthProxyContainer := &corev1.Container{
		Name:            oauthProxyContainerName,
		Image:           image,
		ImagePullPolicy: corev1.PullPolicy(utils.GetPullPolicyFromDockerImage(image)),
		Command:         []string{"/bin/bash", "-c"},
		Args:            []string{args},
		VolumeMounts: []corev1.VolumeMount{
			{
				Name:      oauthProxyVolumeName,
				MountPath: oauthProxyClientSecretMountPath,
				ReadOnly:  true,
			},
		},
		Resources: corev1.ResourceRequirements{
			Limits: corev1.ResourceList{
				corev1.ResourceMemory: resource.MustParse(oauthProxyMemoryLimit),
				corev1.ResourceCPU:    resource.MustParse(oauthProxyCPULimit),
			},
			Requests: corev1.ResourceList{
				corev1.ResourceMemory: resource.MustParse(oauthProxyMemoryRequest),
				corev1.ResourceCPU:    resource.MustParse(oauthProxyCPURequest),
			},
		},
		Ports: []corev1.ContainerPort{
			{
				Name:          oauthProxyContainerName,
				ContainerPort: oauthProxyPort,
				Protocol:      "TCP",
			},
		},
		ReadinessProbe: &corev1.Probe{
			ProbeHandler: corev1.ProbeHandler{
				HTTPGet: &corev1.HTTPGetAction{
					Path:   "/oauth/healthz",
					Port:   intstr.FromInt32(oauthProxyPort),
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
					Path:   "/oauth/healthz",
					Port:   intstr.FromInt32(oauthProxyPort),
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

	oauthProxyOverrides := ptr.Deref(cheCtx.CheCluster.Spec.DevEnvironments.OAuthProxyContainer, chev2.Container{})

	containers := []corev1.Container{*oauthProxyContainer}
	overrides := []chev2.Container{oauthProxyOverrides}
	if err := resources.Container.Customize(cheCtx, routing.GetNamespace(), containers, overrides); err != nil {
		return err
	}

	objs.PodAdditions.Containers = append(objs.PodAdditions.Containers, containers...)

	volume := corev1.Volume{
		Name: oauthProxyVolumeName,
		VolumeSource: corev1.VolumeSource{
			Secret: &corev1.SecretVolumeSource{
				SecretName:  getOAuthProxyTokenSecretName(routing),
				DefaultMode: new(int32(420)),
			},
		},
	}
	objs.PodAdditions.Volumes = append(objs.PodAdditions.Volumes, volume)

	return nil
}

func (c *CheRoutingSolver) provisionOAuthProxyServiceAccount(
	cheCtx *chetypes.CheContext,
	objs *solvers.RoutingObjects,
	routing *dwo.DevWorkspaceRouting,
) error {
	proxyRoutes := getOAuthProxyRoutes(routing, objs.Routes)
	if len(proxyRoutes) == 0 {
		return fmt.Errorf("failed to find Route for secure endpoint of DevWorkspace %s in namespace %s",
			routing.Spec.DevWorkspaceId, routing.Namespace)
	}

	if err := c.syncOAuthProxyServiceAccount(cheCtx, routing, proxyRoutes); err != nil {
		return err
	}

	return c.syncOAuthProxyServiceAccountTokenSecret(cheCtx, routing)
}

func (c *CheRoutingSolver) syncOAuthProxyServiceAccount(
	cheCtx *chetypes.CheContext,
	routing *dwo.DevWorkspaceRouting,
	proxyRoutes map[string]string,
) error {
	redirectRefAnnotations := map[string]string{}
	for routeName, predictableSuffix := range proxyRoutes {
		reference := fmt.Sprintf(`{"kind":"OAuthRedirectReference","apiVersion":"v1","reference":{"kind":"Route","name":%q}}`, routeName)
		redirectRefAnnotations[fmt.Sprintf("%s%s", oauthRedirectReferenceAnnotationPrefix, predictableSuffix)] = reference
	}

	name := getOAuthProxyServiceAccountName(routing)

	sa := &corev1.ServiceAccount{}
	exists, err := resources.ServiceAccount.Get(cheCtx, name, routing.Namespace, sa)
	if err != nil {
		return err
	}

	if !exists {
		sa = &corev1.ServiceAccount{
			ObjectMeta: metav1.ObjectMeta{
				Name:      name,
				Namespace: routing.Namespace,
				Labels: map[string]string{
					dwconstants.DevWorkspaceIDLabel:    routing.Spec.DevWorkspaceId,
					constants.KubernetesPartOfLabelKey: constants.CheEclipseOrg,
				},
				Annotations: redirectRefAnnotations,
			},
		}

		if err := controllerutil.SetControllerReference(routing, sa, cheCtx.ClusterAPI.Scheme); err != nil {
			return err
		}
		return resources.ServiceAccount.Sync(cheCtx, sa)
	}

	sa.Annotations = utils.NonNilMap(sa.Annotations)
	maps.DeleteFunc(sa.Annotations, func(key string, _ string) bool {
		return strings.HasPrefix(key, oauthRedirectReferenceAnnotationPrefix)
	})
	maps.Copy(sa.Annotations, redirectRefAnnotations)

	if err := controllerutil.SetControllerReference(routing, sa, cheCtx.ClusterAPI.Scheme); err != nil {
		return err
	}
	return resources.ServiceAccount.Sync(cheCtx, sa)
}

func (c *CheRoutingSolver) syncOAuthProxyServiceAccountTokenSecret(
	cheCtx *chetypes.CheContext,
	routing *dwo.DevWorkspaceRouting,
) error {
	name := getOAuthProxyTokenSecretName(routing)

	secret := &corev1.Secret{}
	exists, err := resources.Secret.Get(cheCtx, name, routing.Namespace, secret)
	if err != nil {
		return err
	}
	if exists {
		if len(secret.Data) == 0 {
			// controller populates data asynchronously
			return &solvers.RoutingNotReady{Retry: 5 * time.Second}
		}
	} else {
		secret = &corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{
				Name:      name,
				Namespace: routing.Namespace,
				Labels: map[string]string{
					dwconstants.DevWorkspaceIDLabel:    routing.Spec.DevWorkspaceId,
					constants.KubernetesPartOfLabelKey: constants.CheEclipseOrg,
				},
				Annotations: map[string]string{
					"kubernetes.io/service-account.name": getOAuthProxyServiceAccountName(routing),
				},
			},
			Type: corev1.SecretTypeServiceAccountToken,
		}

		if err := controllerutil.SetControllerReference(routing, secret, cheCtx.ClusterAPI.Scheme); err != nil {
			return err
		}
		if err := resources.Secret.Sync(cheCtx, secret); err != nil {
			return err
		}

		// the token is populated asynchronously by the service account token controller
		return &solvers.RoutingNotReady{Retry: 5 * time.Second}
	}

	return nil
}

// getOAuthProxyRoutes returns the Routes exposing the workspace secure endpoints served by the
// oauth-proxy sidecar, as a map of the Route name to the port the Route targets.
func getOAuthProxyRoutes(routing *dwo.DevWorkspaceRouting, routes []routev1.Route) map[string]string {
	secureEndpoints := map[string]bool{}
	for _, endpoints := range routing.Spec.Endpoints {
		for _, e := range endpoints {
			if isOAuthProxyEndpoint(e) {
				secureEndpoints[e.Name] = true
			}
		}
	}

	proxyRoutes := map[string]string{}
	for _, route := range routes {
		if secureEndpoints[route.Annotations[dwdefaults.ConfigAnnotationEndpointName]] {
			proxyRoutes[route.Name] = route.Spec.Port.TargetPort.String()
		}
	}

	return proxyRoutes
}

// resolveOAuthProxyPorts returns whether the workspace pod needs the oauth-proxy sidecar,
// and if so, the two ports it is configured with:
//   - oauthProxyPort - the port the sidecar listens on, taken from the endpoint's
//     oauthProxyPort attribute or the default when the attribute is unset
//   - upstreamPort - the port of the application behind the secure endpoint, i.e. the
//     endpoint targetPort
func resolveOAuthProxyPorts(
	routing *dwo.DevWorkspaceRouting,
) (found bool, oauthProxyPort, upstreamPort int32, err error) {
	for _, componentName := range slices.Sorted(maps.Keys(routing.Spec.Endpoints)) {
		for _, e := range routing.Spec.Endpoints[componentName] {
			if !isOAuthProxyEndpoint(e) {
				continue
			}

			if found {
				cause := fmt.Sprintf("only one secure endpoint per workspace is currently supported, found endpoint %s/%s", componentName, e.Name)
				return false, 0, 0, oauthProxyErrorf(routing, cause)
			}

			port, err := getOAuthProxyPort(e)
			if err != nil {
				cause := fmt.Sprintf("endpoint %s/%s: %v", componentName, e.Name, err)
				return false, 0, 0, oauthProxyErrorf(routing, cause)
			}

			if cause := findOAuthProxyPortConflict(routing, int(port)); cause != "" {
				cause = fmt.Sprintf("endpoint %s/%s: '%s' %d %s", componentName, e.Name, oauthProxyPortAttributeName, port, cause)
				return false, 0, 0, oauthProxyErrorf(routing, cause)
			}

			if cause := findTargetPortConflict(routing, componentName, e); cause != "" {
				cause = fmt.Sprintf("endpoint %s/%s: targetPort %d %s", componentName, e.Name, e.TargetPort, cause)
				return false, 0, 0, oauthProxyErrorf(routing, cause)
			}

			if cause := findOAuthProxyNameConflict(routing); cause != "" {
				return false, 0, 0, oauthProxyErrorf(routing, cause)
			}

			found = true
			oauthProxyPort = port
			upstreamPort = int32(e.TargetPort)
		}
	}

	return found, oauthProxyPort, upstreamPort, nil
}

func getOAuthProxyPort(e dwo.Endpoint) (int32, error) {
	value := e.Attributes.GetString(oauthProxyPortAttributeName, nil)
	if value == "" {
		return defaultOAuthProxyPort, nil
	}

	port, err := strconv.Atoi(value)
	if err != nil || port < 1 || port > math.MaxUint16 {
		return 0, &solvers.RoutingInvalid{
			Reason: fmt.Sprintf("'%s' attribute must be a port number between 1 and %d, got '%s'", oauthProxyPortAttributeName, math.MaxUint16, value),
		}
	}

	return int32(port), nil
}

// findOAuthProxyPortConflict returns the reason why the oauth-proxy sidecar can't listen on
// the given port, or an empty string when the port is free.
func findOAuthProxyPortConflict(routing *dwo.DevWorkspaceRouting, oauthProxyPort int) string {
	if oauthProxyPort == wsGatewayPort {
		return fmt.Sprintf("must differ from the port %d of the workspace gateway", wsGatewayPort)
	}

	for _, componentName := range slices.Sorted(maps.Keys(routing.Spec.Endpoints)) {
		for _, e := range routing.Spec.Endpoints[componentName] {
			if e.TargetPort == oauthProxyPort {
				return fmt.Sprintf("must differ from the targetPort of the endpoint %s/%s", componentName, e.Name)
			}
		}
	}

	return ""
}

// findTargetPortConflict returns the reason why the secure endpoint can't be served by the
// oauth-proxy sidecar because its targetPort is taken by the workspace gateway or shared with
// another exposed endpoint, or an empty string when there is no conflict. The common Service
// already exposes such a port, so it would not be forwarded to the oauth-proxy and in-cluster
// clients could bypass it.
func findTargetPortConflict(
	routing *dwo.DevWorkspaceRouting,
	secureComponentName string,
	secureEndpoint dwo.Endpoint,
) string {
	if secureEndpoint.TargetPort == wsGatewayPort {
		return fmt.Sprintf("must differ from the port %d of the workspace gateway", wsGatewayPort)
	}

	for _, componentName := range slices.Sorted(maps.Keys(routing.Spec.Endpoints)) {
		for _, e := range routing.Spec.Endpoints[componentName] {
			if componentName == secureComponentName && e.Name == secureEndpoint.Name {
				continue
			}

			if dw.EndpointExposure(e.Exposure) == dw.NoneEndpointExposure {
				continue
			}

			if e.TargetPort == secureEndpoint.TargetPort {
				return fmt.Sprintf("is shared with the endpoint %s/%s", componentName, e.Name)
			}
		}
	}

	return ""
}

// findOAuthProxyNameConflict returns the reason why the oauth-proxy sidecar can't be added to
// the workspace pod because a workspace machine shares the sidecar's container
// or an empty string when there is no such machine.
func findOAuthProxyNameConflict(routing *dwo.DevWorkspaceRouting) string {
	for _, machineName := range slices.Sorted(maps.Keys(routing.Spec.Endpoints)) {
		if machineName == oauthProxyContainerName {
			return fmt.Sprintf("machine '%s' conflicts with the oauth-proxy sidecar container name", machineName)
		}
	}

	return ""
}

// endpointServicePort returns the name and the number of the ServicePort exposing
// the given endpoint: the oauth-proxy listen port for secure endpoints served by
// the sidecar, the endpoint targetPort for all the others.
func endpointServicePort(e dwo.Endpoint) (portName string, port int32, err error) {
	portName = dwocommon.EndpointName(e.Name)
	port = int32(e.TargetPort)

	if isOAuthProxyEndpoint(e) {
		port, err = getOAuthProxyPort(e)
		if err != nil {
			return "", 0, err
		}
		portName = fmt.Sprintf("oauth-proxy-%d", port)
	}

	return portName, port, nil
}

func oauthProxyErrorf(routing *dwo.DevWorkspaceRouting, cause string) error {
	return &solvers.RoutingInvalid{
		Reason: fmt.Sprintf("failed to configure oauth-proxy for DevWorkspace %s in namespace %s: %s",
			routing.Spec.DevWorkspaceId, routing.Namespace, cause),
	}
}

func getOAuthProxyServiceAccountName(routing *dwo.DevWorkspaceRouting) string {
	return oauthProxyServiceAccountPrefix + routing.Spec.DevWorkspaceId
}

func getOAuthProxyTokenSecretName(routing *dwo.DevWorkspaceRouting) string {
	return getOAuthProxyServiceAccountName(routing) + "-token"
}

// isOAuthProxyEndpoint returns true if the endpoint is exposed with a dedicated Route
// and must be authenticated by the oauth-proxy sidecar.
func isOAuthProxyEndpoint(e dwo.Endpoint) bool {
	return e.Secure &&
		!operatordefaults.IsSecureEndpointsDisabled() &&
		infrastructure.IsOpenShiftOAuthEnabled() &&
		dw.EndpointExposure(e.Exposure) == dw.PublicEndpointExposure &&
		e.Attributes.GetString(urlRewriteSupportedEndpointAttributeName, nil) != "true"
}

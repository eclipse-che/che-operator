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
	"context"
	"fmt"
	"path"
	"regexp"
	"strings"

	dw "github.com/devfile/api/v2/pkg/apis/workspaces/v1alpha2"
	"github.com/eclipse-che/che-operator/pkg/common/chetypes"
	"github.com/eclipse-che/che-operator/pkg/provision/clientwrapper"
	"github.com/eclipse-che/che-operator/pkg/provision/resources"
	"k8s.io/utils/ptr"

	"github.com/eclipse-che/che-operator/pkg/common/constants"
	defaults "github.com/eclipse-che/che-operator/pkg/common/operator-defaults"
	"github.com/eclipse-che/che-operator/pkg/common/utils"

	"github.com/eclipse-che/che-operator/pkg/deploy/gateway"
	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/util/intstr"

	dwo "github.com/devfile/devworkspace-operator/apis/controller/v1alpha1"
	"github.com/devfile/devworkspace-operator/controllers/controller/devworkspacerouting/solvers"
	dwocommon "github.com/devfile/devworkspace-operator/pkg/common"
	dwconstants "github.com/devfile/devworkspace-operator/pkg/constants"
	chev2 "github.com/eclipse-che/che-operator/api/v2"
	dwdefaults "github.com/eclipse-che/che-operator/controllers/devworkspace/defaults"
	"github.com/eclipse-che/che-operator/pkg/common/infrastructure"
	routeV1 "github.com/openshift/api/route/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	v1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/yaml"
)

const (
	uniqueEndpointAttributeName              = "unique"
	urlRewriteSupportedEndpointAttributeName = "urlRewriteSupported"
	endpointURLPrefixPattern                 = "/%s/%s/%d"
	// note - che-theia DEPENDS on this format - we should not change this unless crosschecked with the che-theia impl
	uniqueEndpointURLPrefixPattern = "/%s/%s/%s"
	wsGatewayPort                  = 3030
	wsGatewayName                  = "che-gateway"
)

func (c *CheRoutingSolver) cheSpecObjects(cheCtx *chetypes.CheContext, routing *dwo.DevWorkspaceRouting, workspaceMeta solvers.DevWorkspaceMetadata) (solvers.RoutingObjects, error) {
	objs := solvers.RoutingObjects{}

	// validate the secure endpoints before provisioning anything, so that a misconfigured
	// endpoint fails the routing with a RoutingInvalid error instead of being retried forever
	hasOAuthProxyEndpoint, oauthProxyPort, upstreamPort, err := resolveOAuthProxyPorts(routing)
	if err != nil {
		return solvers.RoutingObjects{}, err
	}

	if err := c.provisionServices(cheCtx, &objs, routing, workspaceMeta); err != nil {
		return solvers.RoutingObjects{}, err
	}

	if err := c.provisionRouting(cheCtx, &objs, routing, workspaceMeta); err != nil {
		return solvers.RoutingObjects{}, err
	}

	if err := c.provisionPodAdditions(cheCtx, &objs, routing); err != nil {
		return solvers.RoutingObjects{}, err
	}

	if hasOAuthProxyEndpoint {
		if err := c.provisionOAuthProxyPodAdditions(cheCtx, &objs, routing, oauthProxyPort, upstreamPort); err != nil {
			return solvers.RoutingObjects{}, err
		}

		if err := c.provisionOAuthProxyServiceAccount(cheCtx, &objs, routing); err != nil {
			return solvers.RoutingObjects{}, err
		}
	}

	return objs, nil
}

func (c *CheRoutingSolver) provisionServices(
	cheCtx *chetypes.CheContext,
	objs *solvers.RoutingObjects,
	routing *dwo.DevWorkspaceRouting,
	workspaceMeta solvers.DevWorkspaceMetadata,
) error {
	services, err := solvers.GetDiscoverableServicesForEndpoints(cheCtx.Context, routing.Spec.Endpoints, workspaceMeta, cheCtx.ClusterAPI.NonCachingClient)
	if err != nil {
		return fmt.Errorf("failed to generate discoverable Services for DevWorkspaceRouting %s/%s: %w", routing.Namespace, routing.Name, err)
	}
	objs.Services = services

	commonService := &corev1.Service{
		ObjectMeta: v1.ObjectMeta{
			Name:      dwocommon.ServiceName(routing.Spec.DevWorkspaceId),
			Namespace: routing.Namespace,
			Labels: map[string]string{
				dwconstants.DevWorkspaceIDLabel:    routing.Spec.DevWorkspaceId,
				constants.KubernetesPartOfLabelKey: constants.CheEclipseOrg,
			},
		},
		Spec: corev1.ServiceSpec{
			Selector: routing.Spec.PodSelector,
			Type:     corev1.ServiceTypeClusterIP,
			Ports: []corev1.ServicePort{
				{
					Name:       dwocommon.EndpointName("ws-route"),
					Protocol:   corev1.ProtocolTCP,
					Port:       int32(wsGatewayPort),
					TargetPort: intstr.FromInt(wsGatewayPort),
				},
			},
		},
	}
	objs.Services = append(objs.Services, *commonService)

	additionalLabels := dwdefaults.GetLabelsForComponent(cheCtx.CheCluster, "exposure")

	for i := range objs.Services {
		// need to use a ref otherwise s would be a copy
		s := &objs.Services[i]

		if s.Labels == nil {
			s.Labels = map[string]string{}
		}

		for k, v := range additionalLabels {

			if len(s.Labels[k]) == 0 {
				s.Labels[k] = v
			}
		}

		if s.Annotations == nil {
			s.Annotations = map[string]string{}
		}
	}

	return nil
}

func (c *CheRoutingSolver) provisionRouting(cheCtx *chetypes.CheContext, objs *solvers.RoutingObjects, routing *dwo.DevWorkspaceRouting, workspaceMeta solvers.DevWorkspaceMetadata) error {
	// k, now we have to create our own objects for configuring the gateway
	configMaps, err := c.getGatewayConfigsAndFillRoutingObjects(cheCtx, workspaceMeta.DevWorkspaceId, routing, objs)
	if err != nil {
		return err
	}

	// solvers.RoutingObjects does not currently support ConfigMaps, so we have to actually create it in cluster
	for _, cm := range configMaps {
		if err = c.clusterAPI.ClientWrapper.Sync(
			cheCtx.Context,
			&cm,
			&clientwrapper.SyncOptions{MergeLabels: true, MergeAnnotations: true}); err != nil {
			return err
		}
	}

	return nil
}

func (c *CheRoutingSolver) provisionPodAdditions(
	cheCtx *chetypes.CheContext,
	objs *solvers.RoutingObjects,
	routing *dwo.DevWorkspaceRouting,
) error {
	objs.PodAdditions = &dwo.PodAdditions{
		Containers: []corev1.Container{},
		Volumes:    []corev1.Volume{},
	}

	image := gateway.GetWorkspaceGatewayImage(cheCtx.CheCluster)

	gatewayContainer := &corev1.Container{
		Name:            wsGatewayName,
		Image:           image,
		ImagePullPolicy: corev1.PullPolicy(utils.GetPullPolicyFromDockerImage(image)),
		VolumeMounts: []corev1.VolumeMount{
			{
				Name:      wsGatewayName,
				MountPath: "/etc/traefik",
			},
		},
		Resources: corev1.ResourceRequirements{
			Limits: corev1.ResourceList{
				corev1.ResourceMemory: resource.MustParse(constants.DefaultGatewayMemoryLimit),
				corev1.ResourceCPU:    resource.MustParse(constants.DefaultGatewayCpuLimit),
			},
			Requests: corev1.ResourceList{
				corev1.ResourceMemory: resource.MustParse(constants.DefaultGatewayMemoryRequest),
				corev1.ResourceCPU:    resource.MustParse(constants.DefaultGatewayCpuRequest),
			},
		},
	}

	gatewayContainerOverride := ptr.Deref(cheCtx.CheCluster.Spec.DevEnvironments.GatewayContainer, chev2.Container{})

	containers := []corev1.Container{*gatewayContainer}
	overrides := []chev2.Container{gatewayContainerOverride}
	if err := resources.Container.Customize(cheCtx, routing.GetNamespace(), containers, overrides); err != nil {
		return err
	}

	objs.PodAdditions.Containers = append(objs.PodAdditions.Containers, containers...)

	gatewayCMName := dwdefaults.GetGatewayWorkspaceConfigMapName(routing.Spec.DevWorkspaceId)
	volume := corev1.Volume{
		Name:         wsGatewayName,
		VolumeSource: resources.VolumeSource.FromConfigMap(gatewayCMName),
	}
	objs.PodAdditions.Volumes = append(objs.PodAdditions.Volumes, volume)

	return nil
}

func (c *CheRoutingSolver) cheExposedEndpoints(gatewayHost string, workspaceID string, componentEndpoints map[string]dwo.EndpointList, routingObj solvers.RoutingObjects) (exposedEndpoints map[string]dwo.ExposedEndpointList, ready bool, err error) {
	exposedEndpoints = map[string]dwo.ExposedEndpointList{}

	// This is reached from GetExposedEndpoints, whose RoutingSolver interface signature
	// provides no context, so cancellation cannot be honored on this path.
	endpointStrategy := getEndpointPathStrategy(context.TODO(), c.clusterAPI.Client, workspaceID, routingObj.Services[0].Namespace, routingObj.Services[0].ObjectMeta.OwnerReferences[0].Name)

	for component, endpoints := range componentEndpoints {
		for _, endpoint := range endpoints {
			if dw.EndpointExposure(endpoint.Exposure) == dw.NoneEndpointExposure {
				continue
			}

			scheme := determineEndpointScheme(endpoint)

			if !isExposableScheme(scheme) {
				// we cannot expose non-http endpoints publicly, because ingresses/routes only support http(s)
				continue
			}

			// The gateway server must not be set up
			// Endpoint url is set to the service hostname
			if dw.EndpointExposure(endpoint.Exposure) == dw.InternalEndpointExposure {
				internalUrl := getServiceURL(int32(endpoint.TargetPort), workspaceID, routingObj.Services[0].Namespace)
				exposedEndpoints[component] = append(exposedEndpoints[component], dwo.ExposedEndpoint{
					Name:       endpoint.Name,
					Url:        internalUrl,
					Attributes: endpoint.Attributes,
				})

				continue
			}

			// try to find the endpoint in the ingresses/routes first. If it is there, it is exposed on a subdomain
			// otherwise it is exposed through the gateway
			var endpointURL string
			if infrastructure.IsOpenShift() {
				route, err := findRouteForEndpoint(component, endpoint, &routingObj, workspaceID)
				if err != nil {
					return nil, false, err
				}
				if route != nil {
					endpointURL = path.Join(route.Spec.Host, endpoint.Path)
				}
			} else {
				ingress, err := findIngressForEndpoint(component, endpoint, &routingObj)
				if err != nil {
					return nil, false, err
				}
				if ingress != nil {
					endpointURL = path.Join(ingress.Spec.Rules[0].Host, endpoint.Path)
				}
			}

			if endpointURL == "" {
				if gatewayHost == "" {
					// the gateway has not yet established the host
					return map[string]dwo.ExposedEndpointList{}, false, nil
				}

				publicURLPrefix := getPublicURLPrefixForEndpoint(component, endpoint, endpointStrategy)
				endpointURL = path.Join(gatewayHost, publicURLPrefix, endpoint.Path)
			}

			publicURL := scheme + "://" + endpointURL

			// path.Join() removes the trailing slashes, so make sure to reintroduce that if required.
			if endpoint.Path == "" || strings.HasSuffix(endpoint.Path, "/") {
				publicURL = publicURL + "/"
			}

			exposedEndpoints[component] = append(exposedEndpoints[component], dwo.ExposedEndpoint{
				Name:       endpoint.Name,
				Url:        publicURL,
				Attributes: endpoint.Attributes,
			})
		}
	}

	return exposedEndpoints, true, nil
}

func isExposableScheme(scheme string) bool {
	return strings.HasPrefix(scheme, "http") || strings.HasPrefix(scheme, "ws")
}

func secureScheme(scheme string) string {
	switch scheme {
	case "http":
		return "https"
	case "ws":
		return "wss"
	default:
		return scheme
	}
}

func isSecureScheme(scheme string) bool {
	return scheme == "https" || scheme == "wss"
}

func (c *CheRoutingSolver) getGatewayConfigsAndFillRoutingObjects(cheCtx *chetypes.CheContext, workspaceID string, routing *dwo.DevWorkspaceRouting, objs *solvers.RoutingObjects) ([]corev1.ConfigMap, error) {
	restrictedAnno, setRestrictedAnno := routing.Annotations[dwconstants.DevWorkspaceRestrictedAccessAnnotation]

	cmLabels := dwdefaults.AddStandardLabelsForComponent(cheCtx.CheCluster, "gateway-config", dwdefaults.GetGatewayWorkspaceConfigMapLabels(cheCtx.CheCluster))
	cmLabels[dwconstants.DevWorkspaceIDLabel] = workspaceID
	if setRestrictedAnno {
		cmLabels[dwconstants.DevWorkspaceRestrictedAccessAnnotation] = restrictedAnno
	}

	configs := make([]corev1.ConfigMap, 0)
	endpointStrategy := getEndpointPathStrategy(cheCtx.Context, c.clusterAPI.Client, workspaceID, routing.Namespace, routing.Name)

	// first do routing from main che-gateway into workspace service
	if mainWsRouteConfig, err := provisionMainWorkspaceRoute(cheCtx.CheCluster, routing, cmLabels, endpointStrategy); err != nil {
		return nil, err
	} else {
		configs = append(configs, *mainWsRouteConfig)
	}

	// then expose the endpoints
	if infraExposer, err := c.getInfraSpecificExposer(cheCtx, routing, objs, endpointStrategy); err != nil {
		return nil, err
	} else {
		if workspaceConfig, err := exposeAllEndpoints(cheCtx.CheCluster, routing, objs, infraExposer, endpointStrategy); err != nil {
			return nil, err
		} else if workspaceConfig != nil {
			configs = append(configs, *workspaceConfig)
		}
	}

	return configs, nil
}

func getEndpointPathStrategy(ctx context.Context, c client.Client, workspaceId string, namespace string, dwRoutingName string) EndpointStrategy {
	useLegacyPaths := false
	username, err := getNormalizedUsername(ctx, c, namespace)
	if err != nil {
		useLegacyPaths = true
	}

	dwName, err := getNormalizedWkspName(ctx, c, namespace, dwRoutingName)
	if err != nil {
		useLegacyPaths = true
	}

	if useLegacyPaths {
		strategy := new(Legacy)
		strategy.workspaceID = workspaceId
		return strategy
	} else {
		strategy := new(UsernameWkspName)
		strategy.username = username
		strategy.workspaceName = dwName
		strategy.workspaceID = workspaceId
		return strategy
	}
}

func getNormalizedUsername(ctx context.Context, c client.Client, namespace string) (string, error) {
	username, err := getUsernameFromNamespace(ctx, c, namespace)

	if err != nil {
		username, err = getUsernameFromSecret(ctx, c, namespace)
	}

	if err != nil {
		return "", err
	}
	return normalize(username), nil
}

func getUsernameFromSecret(ctx context.Context, c client.Client, namespace string) (string, error) {
	secret := &corev1.Secret{}
	err := c.Get(ctx, client.ObjectKey{Name: "user-profile", Namespace: namespace}, secret)
	if err != nil {
		return "", err
	}
	username := string(secret.Data["name"])
	return normalize(username), nil
}

func getUsernameFromNamespace(ctx context.Context, c client.Client, namespace string) (string, error) {
	nsInfo := &corev1.Namespace{}
	err := c.Get(ctx, client.ObjectKey{Name: namespace}, nsInfo)
	if err != nil {
		return "", err
	}

	notFoundError := fmt.Errorf("username not found in namespace %s", namespace)

	if nsInfo.GetAnnotations() == nil {
		return "", notFoundError
	}

	username, exists := nsInfo.GetAnnotations()["che.eclipse.org/username"]

	if exists {
		return username, nil
	}

	return "", notFoundError
}

func getNormalizedWkspName(ctx context.Context, c client.Client, namespace string, routingName string) (string, error) {
	routing := &dwo.DevWorkspaceRouting{}
	err := c.Get(ctx, client.ObjectKey{Name: routingName, Namespace: namespace}, routing)
	if err != nil {
		return "", err
	}
	return normalize(routing.ObjectMeta.OwnerReferences[0].Name), nil
}

func normalize(username string) string {
	r1 := regexp.MustCompile(`[^-a-zA-Z0-9]`)
	r2 := regexp.MustCompile(`-+`)
	r3 := regexp.MustCompile(`^-|-$`)

	result := r1.ReplaceAllString(username, "-") // replace invalid chars with '-'
	result = r2.ReplaceAllString(result, "-")    // replace multiple '-' with single ones
	result = r3.ReplaceAllString(result, "")     // trim dashes at beginning/end
	return strings.ToLower(result)
}

func (c *CheRoutingSolver) getInfraSpecificExposer(cheCtx *chetypes.CheContext, routing *dwo.DevWorkspaceRouting, objs *solvers.RoutingObjects, endpointStrategy EndpointStrategy) (func(info *EndpointInfo) error, error) {
	if infrastructure.IsOpenShift() {
		exposer := &RouteExposer{}
		if err := exposer.initFrom(cheCtx.Context, c.clusterAPI.Client, cheCtx.CheCluster, routing); err != nil {
			return nil, err
		}
		return func(info *EndpointInfo) error {
			route, err := exposer.getRouteForService(cheCtx.Context, info, endpointStrategy, c.clusterAPI.Client, cheCtx.CheCluster)
			if route != nil {
				objs.Routes = append(objs.Routes, *route)
			}
			return err
		}, nil
	} else {
		exposer := &IngressExposer{}
		if err := exposer.initFrom(cheCtx.Context, c.clusterAPI.Client, cheCtx.CheCluster, routing, c.clusterAPI.Scheme); err != nil {
			return nil, err
		}
		return func(info *EndpointInfo) error {
			ingress := exposer.getIngressForService(info, endpointStrategy, cheCtx.CheCluster)
			objs.Ingresses = append(objs.Ingresses, ingress)
			return nil
		}, nil
	}
}

func exposeAllEndpoints(cheCluster *chev2.CheCluster, routing *dwo.DevWorkspaceRouting, objs *solvers.RoutingObjects, ingressExpose func(*EndpointInfo) error, endpointStrategy EndpointStrategy) (*corev1.ConfigMap, error) {
	wsRouteConfig := gateway.CreateEmptyTraefikConfig()

	commonService := getCommonService(objs, routing.Spec.DevWorkspaceId)
	if commonService == nil {
		return nil, fmt.Errorf("could not find the common service for workspace '%s'", routing.Spec.DevWorkspaceId)
	}

	order := 1
	for componentName, endpoints := range routing.Spec.Endpoints {
		for _, e := range endpoints {
			if dw.EndpointExposure(e.Exposure) == dw.NoneEndpointExposure {
				continue
			}

			// secure endpoints served by the oauth-proxy sidecar are exposed on the sidecar's
			// listen port; all the other endpoints on the endpoint targetPort
			exposedPortName, exposedPort, err := endpointServicePort(e)
			if err != nil {
				return nil, err
			}

			if e.Attributes.GetString(urlRewriteSupportedEndpointAttributeName, nil) != "true" {
				if isOAuthProxyEndpoint(e) {
					if !containPort(commonService, int32(e.TargetPort)) {
						// keeps the original endpoint targetPort reachable on the common Service,
						// but forwards it to the oauth-proxy so in-cluster clients must authenticate too
						commonService.Spec.Ports = append(commonService.Spec.Ports,
							corev1.ServicePort{
								Name:       dwocommon.EndpointName(e.Name),
								Protocol:   corev1.ProtocolTCP,
								Port:       int32(e.TargetPort),
								TargetPort: intstr.FromInt32(exposedPort),
							},
						)
					}
				}

				if !containPort(commonService, exposedPort) {
					commonService.Spec.Ports = append(commonService.Spec.Ports,
						corev1.ServicePort{
							Name:       exposedPortName,
							Protocol:   corev1.ProtocolTCP,
							Port:       exposedPort,
							TargetPort: intstr.FromInt32(exposedPort),
						},
					)
				}
			}

			if dw.EndpointExposure(e.Exposure) != dw.PublicEndpointExposure {
				continue
			}

			if e.Attributes.GetString(urlRewriteSupportedEndpointAttributeName, nil) == "true" {
				addEndpointToTraefikConfig(componentName, e, wsRouteConfig, cheCluster, routing, endpointStrategy)
			} else {
				service, err := determineEndpointService(objs, e, commonService)
				if err != nil {
					return nil, err
				}

				if service != commonService && isOAuthProxyEndpoint(e) {
					if !containPort(service, exposedPort) {
						// exposes the oauth-proxy listen port on the endpoint Service,
						// so that the Route can target it
						service.Spec.Ports = append(service.Spec.Ports,
							corev1.ServicePort{
								Name:       exposedPortName,
								Protocol:   corev1.ProtocolTCP,
								Port:       exposedPort,
								TargetPort: intstr.FromInt32(exposedPort),
							},
						)
					}

					// replace the targetPort of the port in-cluster clients discovered with
					// the proxy listen port: the port keeps its number, but its traffic now
					// goes through the oauth-proxy instead of straight to the application
					for i := range service.Spec.Ports {
						if service.Spec.Ports[i].Port == int32(e.TargetPort) {
							service.Spec.Ports[i].TargetPort = intstr.FromInt32(exposedPort)
							break
						}
					}
				}

				err = ingressExpose(&EndpointInfo{
					order:         order,
					componentName: componentName,
					endpointName:  e.Name,
					port:          exposedPort,
					scheme:        determineEndpointScheme(e),
					service:       service,
					annotations:   e.Annotations,
				})
				if err != nil {
					return nil, err
				}
				order = order + 1
			}
		}
	}

	contents, err := yaml.Marshal(wsRouteConfig)
	if err != nil {
		logger.Error(err, "can't serialize traefik config")
		return nil, err
	}

	wsConfigMap := &corev1.ConfigMap{
		ObjectMeta: v1.ObjectMeta{
			Name:      dwdefaults.GetGatewayWorkspaceConfigMapName(routing.Spec.DevWorkspaceId),
			Namespace: routing.Namespace,
			Labels: map[string]string{
				dwconstants.DevWorkspaceIDLabel:    routing.Spec.DevWorkspaceId,
				constants.KubernetesPartOfLabelKey: constants.CheEclipseOrg,
			},
		},
		Data: map[string]string{},
	}

	wsConfigMap.Data["workspace.yml"] = string(contents)
	wsConfigMap.Data["traefik.yml"] = fmt.Sprintf(`
entrypoints:
  http:
    address: ":%d"
    forwardedHeaders:
      insecure: true
global:
  checkNewVersion: false
  sendAnonymousUsage: false
providers:
  file:
    filename: "/etc/traefik/workspace.yml"
    watch: false
log:
  level: "INFO"`, wsGatewayPort)

	return wsConfigMap, nil
}

func getCommonService(objs *solvers.RoutingObjects, dwId string) *corev1.Service {
	commonServiceName := dwocommon.ServiceName(dwId)
	for i, svc := range objs.Services {
		if svc.Name == commonServiceName {
			return &objs.Services[i]
		}
	}
	return nil
}

func getEndpointService(objs *solvers.RoutingObjects, endpoint dwo.Endpoint) *corev1.Service {
	endpointServiceName := dwocommon.EndpointName(endpoint.Name)
	for i := range objs.Services {
		if objs.Services[i].Name == endpointServiceName {
			return &objs.Services[i]
		}
	}
	return nil
}

// Returns the appropriate service to use when exposing an endpoint.
// If the appropriate service could not be found in the given routing objects, an error is returned.
//
// Endpoints with the "discoverable" attribute set have their own service that should be used.
// Endpoints that do not set the "discoverable" attribute should use the common service associated with the workspace.
func determineEndpointService(objs *solvers.RoutingObjects, endpoint dwo.Endpoint, commonService *corev1.Service) (*corev1.Service, error) {
	if endpoint.Attributes.GetBoolean(string(dwo.DiscoverableAttribute), nil) {
		endpointService := getEndpointService(objs, endpoint)
		if endpointService == nil {
			return nil, fmt.Errorf("could not find endpoint-specific service for endpoint '%s'", endpoint.Name)
		}
		return endpointService, nil
	}
	return commonService, nil
}

func containPort(service *corev1.Service, port int32) bool {
	for _, p := range service.Spec.Ports {
		if p.Port == port {
			return true
		}
	}
	return false
}

func provisionMainWorkspaceRoute(cheCluster *chev2.CheCluster, routing *dwo.DevWorkspaceRouting, cmLabels map[string]string, endpointStrategy EndpointStrategy) (*corev1.ConfigMap, error) {
	dwId := routing.Spec.DevWorkspaceId
	dwNamespace := routing.Namespace
	pathPrefix := endpointStrategy.getMainWorkspacePathPrefix()
	priority := 100 + len(pathPrefix)

	cfg := gateway.CreateCommonTraefikConfig(
		dwId,
		fmt.Sprintf("PathPrefix(`%s`)", pathPrefix),
		priority,
		getServiceURL(wsGatewayPort, dwId, dwNamespace),
		[]string{pathPrefix})

	if cheCluster.IsAccessTokenConfigured() {
		cfg.AddAuthHeaderRewrite(dwId)
	}

	// authorize against kube-rbac-proxy in che-gateway. This will be needed for k8s native auth as well.
	cfg.AddAuth(dwId, "http://127.0.0.1:8089?namespace="+dwNamespace)

	add5XXErrorHandling(cfg, dwId)

	// make '/healthz' path of main endpoints reachable from outside
	routeForHealthzEndpoint(cfg, dwId, routing.Spec.Endpoints, priority+1, endpointStrategy)

	if contents, err := yaml.Marshal(cfg); err != nil {
		return nil, err
	} else {
		return &corev1.ConfigMap{
			ObjectMeta: v1.ObjectMeta{
				Name:      dwdefaults.GetGatewayWorkspaceConfigMapName(dwId),
				Namespace: cheCluster.Namespace,
				Labels:    cmLabels,
				Annotations: map[string]string{
					dwdefaults.ConfigAnnotationDevWorkspaceRoutingName:      routing.Name,
					dwdefaults.ConfigAnnotationDevWorkspaceRoutingNamespace: routing.Namespace,
				},
			},
			Data: map[string]string{dwId + ".yml": string(contents)},
		}, nil
	}
}

// add5XXErrorHandling adds traefik middlewares to the traefik config such that
// when a connection cannot be established with the workspace service (causing a 5XX error code), traefik
// routes the request to the dashboard service instead.
func add5XXErrorHandling(cfg *gateway.TraefikConfig, dwId string) {
	// revalidate cache to prevent case where redirect to dashboard after trying to restart an idled workspace
	noCacheHeader := map[string]string{"cache-control": "no-store, max-age=0"}
	cfg.AddResponseHeaders(dwId, noCacheHeader)

	// dashboard service name must match Traefik dashboard service name
	dashboardServiceName := defaults.GetCheFlavor() + "-dashboard"
	cfg.AddErrors(dwId, "500-599", dashboardServiceName, "/")

	// If a connection cannot be established with the workspace service within the `DialTimeout`, traefik
	// will retry the connection with an exponential backoff
	cfg.HTTP.ServersTransports = map[string]*gateway.TraefikConfigServersTransport{}

	cfg.HTTP.ServersTransports[dwId] = &gateway.TraefikConfigServersTransport{
		ForwardingTimeouts: &gateway.TraefikConfigForwardingTimeouts{
			DialTimeout: "2500ms",
		},
	}
	cfg.AddRetry(dwId, 2, "500ms")
	cfg.HTTP.Services[dwId].LoadBalancer.ServersTransport = dwId
}

// makes '/healthz' path of main endpoints reachable from the outside
func routeForHealthzEndpoint(cfg *gateway.TraefikConfig, dwId string, endpoints map[string]dwo.EndpointList, priority int, endpointStrategy EndpointStrategy) {
	for componentName, endpoints := range endpoints {
		for _, e := range endpoints {
			if e.Attributes.GetString(string(dwo.TypeEndpointAttribute), nil) == string(dwo.MainEndpointType) {
				middlewares := []string{dwId + gateway.StripPrefixMiddlewareSuffix}
				if infrastructure.IsOpenShiftOAuthEnabled() {
					middlewares = append(middlewares, dwId+gateway.HeaderRewriteMiddlewareSuffix)
				}
				routeName, endpointPath := endpointStrategy.getEndpointPath(&e, componentName)
				routerName := fmt.Sprintf("%s-%s-healthz", dwId, routeName)
				cfg.HTTP.Routers[routerName] = &gateway.TraefikConfigRouter{
					Rule:        fmt.Sprintf("Path(`%s/healthz`)", endpointStrategy.getEndpointPathPrefix(endpointPath)),
					Service:     dwId,
					Middlewares: middlewares,
					Priority:    priority,
				}
			}
		}
	}
}

func addEndpointToTraefikConfig(componentName string, e dwo.Endpoint, cfg *gateway.TraefikConfig, cheCluster *chev2.CheCluster, routing *dwo.DevWorkspaceRouting, endpointStrategy EndpointStrategy) {
	routeName, prefix := endpointStrategy.getEndpointPath(&e, componentName)
	rulePrefix := fmt.Sprintf("PathPrefix(`%s`)", prefix)
	priority := 100 + len(prefix)

	// skip if exact same route is already exposed
	for _, r := range cfg.HTTP.Routers {
		if r.Rule == rulePrefix {
			return
		}
	}

	name := fmt.Sprintf("%s-%s-%s", routing.Spec.DevWorkspaceId, componentName, routeName)
	cfg.AddComponent(
		name,
		rulePrefix,
		priority,
		fmt.Sprintf("http://127.0.0.1:%d", e.TargetPort),
		[]string{prefix})
	cfg.AddAuth(name, fmt.Sprintf("http://%s.%s:8089?namespace=%s", gateway.GatewayServiceName, cheCluster.Namespace, routing.Namespace))

	// we need to disable auth for '/healthz' path in main endpoint, for now only on OpenShift
	if e.Attributes.GetString(string(dwo.TypeEndpointAttribute), nil) == string(dwo.MainEndpointType) {
		healthzName := name + "-healthz"
		healthzPath := prefix + "/healthz"
		cfg.AddComponent(
			healthzName,
			fmt.Sprintf("Path(`%s`)", healthzPath),
			priority+1,
			fmt.Sprintf("http://127.0.0.1:%d", e.TargetPort),
			[]string{prefix})
	}
}

func findIngressForEndpoint(componentName string, endpoint dwo.Endpoint, objs *solvers.RoutingObjects) (*networkingv1.Ingress, error) {
	// the error can't happen in practice: the endpoint has been validated when the
	// routing objects were provisioned
	_, exposedPort, err := endpointServicePort(endpoint)
	if err != nil {
		return nil, err
	}

	for i := range objs.Ingresses {
		ingress := &objs.Ingresses[i]

		if ingress.Annotations[dwdefaults.ConfigAnnotationComponentName] != componentName ||
			ingress.Annotations[dwdefaults.ConfigAnnotationEndpointName] != endpoint.Name {
			continue
		}

		for r := range ingress.Spec.Rules {
			rule := ingress.Spec.Rules[r]
			for p := range rule.HTTP.Paths {
				path := rule.HTTP.Paths[p]
				if path.Backend.Service.Port.Number == exposedPort {
					return ingress, nil
				}
			}
		}
	}

	return nil, nil
}

func findRouteForEndpoint(componentName string, endpoint dwo.Endpoint, objs *solvers.RoutingObjects, dwId string) (*routeV1.Route, error) {
	// the error can't happen in practice: the endpoint has been validated when the
	// routing objects were provisioned
	_, exposedPort, err := endpointServicePort(endpoint)
	if err != nil {
		return nil, err
	}

	commonService := getCommonService(objs, dwId)
	if commonService == nil {
		return nil, fmt.Errorf("could not find the common service for workspace '%s'", dwId)
	}

	// look the Service up the same way it was chosen when the Route was created
	service, err := determineEndpointService(objs, endpoint, commonService)
	if err != nil {
		return nil, err
	}

	for r := range objs.Routes {
		route := &objs.Routes[r]
		if route.Annotations[dwdefaults.ConfigAnnotationComponentName] == componentName &&
			route.Annotations[dwdefaults.ConfigAnnotationEndpointName] == endpoint.Name &&
			route.Spec.To.Kind == "Service" &&
			route.Spec.To.Name == service.Name &&
			route.Spec.Port.TargetPort.IntValue() == int(exposedPort) {
			return route, nil
		}
	}

	return nil, nil
}

func (c *CheRoutingSolver) cheRoutingFinalize(routing *dwo.DevWorkspaceRouting) error {
	selector := labels.SelectorFromSet(
		labels.Set{
			dwconstants.DevWorkspaceIDLabel: routing.Spec.DevWorkspaceId,
		},
	)

	err := c.clusterAPI.Client.DeleteAllOf(
		context.TODO(),
		&corev1.ConfigMap{},
		&client.DeleteAllOfOptions{
			ListOptions: client.ListOptions{Namespace: routing.Namespace, LabelSelector: selector},
		},
	)
	if err != nil {
		return err
	}

	cheCluster, err := resources.CheCluster.Find(context.TODO(), c.clusterAPI.Client)
	if err != nil {
		return err
	}

	if cheCluster != nil {
		err = c.clusterAPI.Client.DeleteAllOf(
			context.TODO(),
			&corev1.ConfigMap{},
			&client.DeleteAllOfOptions{
				ListOptions: client.ListOptions{Namespace: cheCluster.Namespace, LabelSelector: selector},
			},
		)
		if err != nil {
			return err
		}
	}

	return nil
}

func getServiceURL(port int32, workspaceID string, workspaceNamespace string) string {
	// the default .cluster.local suffix of the internal domain names seems to be configurable, so let's just
	// not use it so we don't have to know about it...
	return fmt.Sprintf("http://%s.%s.svc:%d", dwocommon.ServiceName(workspaceID), workspaceNamespace, port)
}

func getPublicURLPrefixForEndpoint(componentName string, endpoint dwo.Endpoint, endpointStrategy EndpointStrategy) string {
	endpointName := ""
	if endpoint.Attributes.GetString(uniqueEndpointAttributeName, nil) == "true" {
		endpointName = endpoint.Name
	}
	return endpointStrategy.getPublicURLPrefix(int32(endpoint.TargetPort), endpointName, componentName)
}

func determineEndpointScheme(e dwo.Endpoint) string {
	var scheme string
	if e.Protocol == "" {
		scheme = "http"
	} else {
		scheme = string(e.Protocol)
	}

	upgradeToSecure := e.Secure

	// gateway is always on HTTPS, so if the endpoint is served through the gateway, we need to use the TLS'd variant.
	if e.Attributes.GetString(urlRewriteSupportedEndpointAttributeName, nil) == "true" {
		upgradeToSecure = true
	}

	if upgradeToSecure {
		scheme = secureScheme(scheme)
	}

	return scheme
}

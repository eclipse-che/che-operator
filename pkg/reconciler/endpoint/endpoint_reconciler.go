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

package endpoint

import (
	"fmt"
	"maps"
	"strings"

	"github.com/eclipse-che/che-operator/pkg/common/chelabels"
	"github.com/eclipse-che/che-operator/pkg/common/chetypes"
	"github.com/eclipse-che/che-operator/pkg/common/constants"
	"github.com/eclipse-che/che-operator/pkg/common/infrastructure"
	defaults "github.com/eclipse-che/che-operator/pkg/common/operator-defaults"
	"github.com/eclipse-che/che-operator/pkg/deploy/gateway"
	"github.com/eclipse-che/che-operator/pkg/provision/resources"
	"github.com/eclipse-che/che-operator/pkg/reconciler"
	routev1 "github.com/openshift/api/route/v1"
	corev1 "k8s.io/api/core/v1"
	networking "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
)

const (
	serviceName = "che-host"

	metricsPort = int32(8087)
	serverPort  = int32(8080)
)

var (
	defaultIngressAnnotations = map[string]string{
		"kubernetes.io/ingress.class":                       "nginx",
		"nginx.ingress.kubernetes.io/proxy-read-timeout":    "3600",
		"nginx.ingress.kubernetes.io/proxy-connect-timeout": "3600",
		"nginx.ingress.kubernetes.io/ssl-redirect":          "true",
	}
)

type EndpointReconciler struct {
	reconciler.Reconcilable
}

func NewReconciler() *EndpointReconciler {
	return &EndpointReconciler{}
}

func (r *EndpointReconciler) Reconcile(cheCtx *chetypes.CheContext) (reconcile.Result, bool, error) {
	if err := r.syncAll(cheCtx); err != nil {
		return reconcile.Result{},
			false,
			fmt.Errorf("failed to reconcile %s Endpoint: %w", defaults.GetCheFlavor(), err)
	}

	//cheCtx.CheHost = cheHost

	return reconcile.Result{}, true, nil
}

func (r *EndpointReconciler) Finalize(_ *chetypes.CheContext) error {
	return nil
}

func (r *EndpointReconciler) syncAll(cheCtx *chetypes.CheContext) error {
	if err := r.syncCheService(cheCtx); err != nil {
		return err
	}

	if err := r.syncEndpoint(cheCtx); err != nil {
		return err
	}

	return nil
}

func (r *EndpointReconciler) syncCheService(cheCtx *chetypes.CheContext) error {
	labels := chelabels.GetStandardLabels(defaults.GetCheFlavor())

	service := &corev1.Service{
		TypeMeta: metav1.TypeMeta{
			Kind:       "Service",
			APIVersion: "v1",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:      serviceName,
			Namespace: cheCtx.CheCluster.Namespace,
			Labels:    labels,
		},
		Spec: corev1.ServiceSpec{
			Ports: []corev1.ServicePort{
				{
					Name:     "http",
					Port:     serverPort,
					Protocol: "TCP",
				},
			},
			Selector: labels,
		},
	}

	if cheCtx.CheCluster.Spec.Components.Metrics.Enable {
		service.Spec.Ports = append(service.Spec.Ports,
			corev1.ServicePort{
				Name:     "metrics",
				Port:     metricsPort,
				Protocol: "TCP",
			},
		)
	}

	return resources.Service.Sync(cheCtx, service)
}

func (r *EndpointReconciler) syncEndpoint(cheCtx *chetypes.CheContext) error {
	if infrastructure.IsOpenShift() {
		return r.syncRoute(cheCtx)
	}

	return r.syncIngress(cheCtx)
}

func (r *EndpointReconciler) syncRoute(cheCtx *chetypes.CheContext) error {
	route, err := r.buildRoute(cheCtx)
	if err != nil {
		return err
	}

	return resources.Route.Sync(cheCtx, route)
}

func (r *EndpointReconciler) syncIngress(cheCtx *chetypes.CheContext) error {
	ingress := r.buildIngress(cheCtx)
	return resources.Ingress.Sync(cheCtx, ingress)
	//if err := deploy.SyncRouteToCluster(
	//	cheCtx,
	//	server.getComponentName(),
	//	"/",
	//	gateway.GatewayServiceName,
	//	constants.DefaultServerPort,
	//	server.getComponentName()); err != nil {
	//	return "", false, err
	//}
	//
	//route := &routev1.Route{}
	//exists, err := cheCtx.ClusterAPI.ClientWrapper.GetIgnoreNotFound(
	//	cheCtx.Context,
	//	types.NamespacedName{Name: server.getComponentName(), Namespace: cheCtx.CheCluster.Namespace},
	//	route,
	//)
	//if !exists {
	//	return "", false, err
	//}
}

//func (r *EndpointReconciler) exposeCheEndpoint(cheCtx *chetypes.CheContext) (string, bool, error) {
//	if !infrastructure.IsOpenShift() {
//		if _, err := deploy.SyncIngressToCluster(
//			cheCtx,
//			server.getComponentName(),
//			"",
//			gateway.GatewayServiceName,
//			constants.DefaultServerPort,
//			server.getComponentName()); err != nil {
//			return "", false, err
//		}
//
//		ingress := &networking.Ingress{}
//		exists, err := cheCtx.ClusterAPI.ClientWrapper.GetIgnoreNotFound(
//			cheCtx.Context,
//			types.NamespacedName{Name: server.getComponentName(), Namespace: cheCtx.CheCluster.Namespace},
//			ingress,
//		)
//		if !exists {
//			return "", false, err
//		}
//
//		return ingress.Spec.Rules[0].Host, true, nil
//	}
//
//	return route.Spec.Host, true, nil
//}

func (r *EndpointReconciler) buildRoute(cheCtx *chetypes.CheContext) (*routev1.Route, error) {
	labels := chelabels.GetStandardLabels(defaults.GetCheFlavor())
	maps.Copy(labels, cheCtx.CheCluster.Spec.Networking.Labels)

	annotations := map[string]string{}
	maps.Copy(annotations, cheCtx.CheCluster.Spec.Networking.Annotations)

	route := &routev1.Route{
		TypeMeta: metav1.TypeMeta{
			Kind:       "Route",
			APIVersion: routev1.SchemeGroupVersion.String(),
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:        defaults.GetCheFlavor(),
			Namespace:   cheCtx.CheCluster.Namespace,
			Labels:      labels,
			Annotations: annotations,
		},
		Spec: routev1.RouteSpec{
			To: routev1.RouteTargetReference{
				Kind:   "Service",
				Name:   serviceName,
				Weight: new(int32(100)),
			},
			Path: gateway.GatewayServiceName,
			Port: &routev1.RoutePort{
				TargetPort: intstr.FromInt32(serverPort),
			},
			TLS: &routev1.TLSConfig{
				InsecureEdgeTerminationPolicy: routev1.InsecureEdgeTerminationPolicyRedirect,
				Termination:                   routev1.TLSTerminationEdge,
			},
		},
	}

	route.Spec.Host = cheCtx.CheCluster.Spec.Networking.Hostname
	if route.Spec.Host == "" {
		hostSuffix := cheCtx.CheCluster.Spec.Networking.Domain

		if hostSuffix == "" {
			actual := &routev1.Route{}
			exists, err := resources.Route.Get(cheCtx, route.Name, route.Namespace, actual)
			if err != nil {
				return nil, err
			}
			if exists {
				// Get route domain from host
				domainEntries := strings.SplitN(actual.Spec.Host, ".", 2)
				if len(domainEntries) == 2 {
					hostSuffix = domainEntries[1]
				}
			}
		}

		// Usually host has the following format: <name>-<namespace>.<domain>
		// If we know domain then we can create a route with a shorter host: <namespace>.<domain>
		if hostSuffix != "" {
			hostPrefix := "eclipse-che"
			if defaults.GetCheFlavor() == "devspaces" {
				hostPrefix = "devspaces"
			}

			route.Spec.Host = fmt.Sprintf("%s.%s", hostPrefix, hostSuffix)
		}
	}

	tlsSecretName := cheCtx.CheCluster.Spec.Networking.TlsSecretName
	if tlsSecretName != "" {
		secret := &corev1.Secret{}
		exists, err := resources.Secret.Get(cheCtx, tlsSecretName, cheCtx.CheCluster.Namespace, secret)
		if err != nil {
			return nil, err
		}
		if !exists {
			return nil, fmt.Errorf("secret %s/%s not found", tlsSecretName, cheCtx.CheCluster.Namespace)

		}

		route.Spec.TLS.Key = string(secret.Data["tls.key"])
		route.Spec.TLS.Certificate = string(secret.Data["tls.crt"])
	}

	return route, nil
}

func (r *EndpointReconciler) buildIngress(cheCtx *chetypes.CheContext) *networking.Ingress {
	ingressDomain := cheCtx.CheCluster.Spec.Networking.Domain

	labels := chelabels.GetStandardLabels(defaults.GetCheFlavor())
	maps.Copy(labels, cheCtx.CheCluster.Spec.Networking.Labels)

	host := cheCtx.CheCluster.Spec.Networking.Hostname
	if host == "" {
		host = ingressDomain
	}

	var endpointPath, ingressPath string
	if path == "" {
		endpointPath, ingressPath = evaluatePath(component)
	} else {
		ingressPath = path
		endpointPath = path
	}

	annotations := map[string]string{}
	if len(cheCtx.CheCluster.Spec.Networking.Annotations) > 0 {
		maps.Copy(annotations, cheCtx.CheCluster.Spec.Networking.Annotations)
	} else {
		maps.Copy(annotations, defaultIngressAnnotations)

		// Set bigger proxy buffer size to prevent 502 auth error.
		annotations["nginx.ingress.kubernetes.io/proxy-buffer-size"] = "16k"
		annotations["nginx.org/websocket-services"] = serviceName
	}

	ingressClassName := cheCtx.CheCluster.Spec.Networking.IngressClassName
	if ingressClassName == "" {
		ingressClassName = annotations["kubernetes.io/ingress.class"]
	}
	// annotations `kubernetes.io/ingress.class` can not be set when the class field is also set
	delete(annotations, "kubernetes.io/ingress.class")

	ingress := &networking.Ingress{
		TypeMeta: metav1.TypeMeta{
			Kind:       "Ingress",
			APIVersion: networking.SchemeGroupVersion.String(),
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:        defaults.GetCheFlavor(),
			Namespace:   cheCtx.CheCluster.Namespace,
			Labels:      labels,
			Annotations: annotations,
		},
		Spec: networking.IngressSpec{
			IngressClassName: ptr.To(ingressClassName),
			Rules: []networking.IngressRule{
				{
					Host: host,
					IngressRuleValue: networking.IngressRuleValue{
						HTTP: &networking.HTTPIngressRuleValue{
							Paths: []networking.HTTPIngressPath{
								{
									Backend: networking.IngressBackend{
										Service: &networking.IngressServiceBackend{
											Name: serviceName,
											Port: networking.ServiceBackendPort{
												Number: serverPort,
											},
										},
									},
									Path:     ingressPath,
									PathType: new(networking.PathTypeImplementationSpecific),
								},
							},
						},
					},
				},
			},
			TLS: []networking.IngressTLS{
				{
					Hosts:      []string{host},
					SecretName: cheCtx.CheCluster.Spec.Networking.TlsSecretName,
				},
			},
		},
	}

	return ingress
}

// evaluatePath evaluates ingress path (one which is used for rule)
// and endpoint path (one which client should use during endpoint accessing)
func evaluatePath(component string) (endpointPath, ingressPath string) {
	switch component {
	case constants.PluginRegistryName:
		endpointPath = "/" + component
		ingressPath = endpointPath + "/(.*)"
	default:
		ingressPath = "/"
		endpointPath = "/"
	}

	return endpointPath, ingressPath
}

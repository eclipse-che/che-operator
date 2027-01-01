//
// Copyright (c) 2019-2027 Red Hat, Inc.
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
	"time"

	"github.com/eclipse-che/che-operator/pkg/common/cheerrors"
	"github.com/eclipse-che/che-operator/pkg/common/chelabels"
	"github.com/eclipse-che/che-operator/pkg/common/chetypes"
	"github.com/eclipse-che/che-operator/pkg/common/constants"
	"github.com/eclipse-che/che-operator/pkg/common/infrastructure"
	defaults "github.com/eclipse-che/che-operator/pkg/common/operator-defaults"
	"github.com/eclipse-che/che-operator/pkg/common/utils"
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
	metricsPort = int32(8087)
	debugPort   = int32(8000)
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
			fmt.Errorf("failed to reconcile Endpoint: %w", err)
	}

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
			Name:      constants.CheServiceName,
			Namespace: cheCtx.CheCluster.Namespace,
			Labels:    labels,
		},
		Spec: corev1.ServiceSpec{
			Ports: []corev1.ServicePort{
				{
					Name:       "http",
					Port:       constants.DefaultServerPort,
					Protocol:   "TCP",
					TargetPort: intstr.FromInt32(constants.DefaultServerPort),
				},
			},
			Selector: labels,
		},
	}

	if cheCtx.CheCluster.Spec.Components.Metrics.Enable {
		service.Spec.Ports = append(service.Spec.Ports,
			corev1.ServicePort{
				Name:       "metrics",
				Port:       metricsPort,
				Protocol:   "TCP",
				TargetPort: intstr.FromInt32(metricsPort),
			},
		)
	}

	if ptr.Deref(cheCtx.CheCluster.Spec.Components.CheServer.Debug, constants.DefaultServerDebug) {
		service.Spec.Ports = append(service.Spec.Ports,
			corev1.ServicePort{
				Name:       "debug",
				Port:       debugPort,
				Protocol:   "TCP",
				TargetPort: intstr.FromInt32(debugPort),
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

	if err := resources.Route.Sync(cheCtx, route); err != nil {
		return err
	}

	actual := &routev1.Route{}
	exists, err := resources.Route.Get(cheCtx, route.Name, route.Namespace, actual)
	if err != nil {
		return err
	}

	if !exists || actual.Spec.Host == "" {
		return cheerrors.NewNotReadyError(route, 3*time.Second)
	}

	cheCtx.CheHost = actual.Spec.Host
	return nil
}

func (r *EndpointReconciler) syncIngress(cheCtx *chetypes.CheContext) error {
	ingress := r.buildIngress(cheCtx)
	if err := resources.Ingress.Sync(cheCtx, ingress); err != nil {
		return err
	}

	actual := &networking.Ingress{}
	exists, err := resources.Ingress.Get(cheCtx, ingress.Name, ingress.Namespace, actual)
	if err != nil {
		return err
	}

	if !exists || len(actual.Spec.Rules) == 0 || actual.Spec.Rules[0].Host == "" {
		return cheerrors.NewNotReadyError(ingress, 3*time.Second)
	}

	cheCtx.CheHost = actual.Spec.Rules[0].Host
	return nil
}

func (r *EndpointReconciler) buildRoute(cheCtx *chetypes.CheContext) (*routev1.Route, error) {
	labels := chelabels.GetStandardLabels(defaults.GetCheFlavor())
	maps.Copy(labels, cheCtx.CheCluster.Spec.Networking.Labels)

	annotations := map[string]string{}
	maps.Copy(annotations, cheCtx.CheCluster.Spec.Networking.Annotations)

	route := &routev1.Route{
		TypeMeta: metav1.TypeMeta{
			Kind:       "Route",
			APIVersion: routev1.GroupVersion.String(),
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
				Name:   gateway.GatewayServiceName,
				Weight: new(int32(100)),
			},
			Path: "/",
			Port: &routev1.RoutePort{
				TargetPort: intstr.FromInt32(constants.DefaultServerPort),
			},
			TLS: &routev1.TLSConfig{
				InsecureEdgeTerminationPolicy: routev1.InsecureEdgeTerminationPolicyRedirect,
				Termination:                   routev1.TLSTerminationEdge,
			},
			WildcardPolicy: routev1.WildcardPolicyNone,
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
			route.Spec.Host = fmt.Sprintf("%s.%s", r.getDefaultHostPrefix(), hostSuffix)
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
			return nil, fmt.Errorf("failed to find TLS Secret %s/%s", cheCtx.CheCluster.Namespace, tlsSecretName)
		}

		route.Spec.TLS.Key = string(secret.Data["tls.key"])
		route.Spec.TLS.Certificate = string(secret.Data["tls.crt"])
	}

	return route, nil
}

func (r *EndpointReconciler) getDefaultHostPrefix() string {
	// Existed host name, don't change
	if defaults.GetCheFlavor() == "devspaces" {
		return "devspaces"
	}
	return "eclipse-che"
}

func (r *EndpointReconciler) buildIngress(cheCtx *chetypes.CheContext) *networking.Ingress {
	ingressDomain := cheCtx.CheCluster.Spec.Networking.Domain

	labels := chelabels.GetStandardLabels(defaults.GetCheFlavor())
	maps.Copy(labels, cheCtx.CheCluster.Spec.Networking.Labels)

	host := cheCtx.CheCluster.Spec.Networking.Hostname
	if host == "" {
		host = ingressDomain
	}

	annotations := map[string]string{}
	if len(cheCtx.CheCluster.Spec.Networking.Annotations) > 0 {
		maps.Copy(annotations, cheCtx.CheCluster.Spec.Networking.Annotations)
	} else {
		maps.Copy(annotations, constants.DefaultIngressAnnotations)

		// Set bigger proxy buffer size to prevent 502 auth error.
		annotations["nginx.ingress.kubernetes.io/proxy-buffer-size"] = "16k"
		annotations["nginx.org/websocket-services"] = gateway.GatewayServiceName
	}

	ingressClassName := utils.ValueOrDef(
		cheCtx.CheCluster.Spec.Networking.IngressClassName,
		annotations["kubernetes.io/ingress.class"],
	)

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
			Rules: []networking.IngressRule{
				{
					Host: host,
					IngressRuleValue: networking.IngressRuleValue{
						HTTP: &networking.HTTPIngressRuleValue{
							Paths: []networking.HTTPIngressPath{
								{
									Backend: networking.IngressBackend{
										Service: &networking.IngressServiceBackend{
											Name: gateway.GatewayServiceName,
											Port: networking.ServiceBackendPort{
												Number: constants.DefaultServerPort,
											},
										},
									},
									Path:     "/",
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

	// an empty IngressClassName would either be rejected by the API server
	// or detach an existing Ingress from the default IngressClass
	if ingressClassName != "" {
		ingress.Spec.IngressClassName = &ingressClassName
	}

	return ingress
}

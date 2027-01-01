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
	"context"
	"errors"
	"fmt"

	chev2 "github.com/eclipse-che/che-operator/api/v2"
	"github.com/eclipse-che/che-operator/pkg/common/cheerrors"
	"github.com/eclipse-che/che-operator/pkg/common/clusterapi"
	"github.com/eclipse-che/che-operator/pkg/common/constants"
	"github.com/eclipse-che/che-operator/pkg/common/infrastructure"
	defaults "github.com/eclipse-che/che-operator/pkg/common/operator-defaults"
	"github.com/eclipse-che/che-operator/pkg/common/test"
	"github.com/eclipse-che/che-operator/pkg/deploy/gateway"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	routev1 "github.com/openshift/api/route/v1"
	corev1 "k8s.io/api/core/v1"
	networking "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func cheCluster(mutate func(spec *chev2.CheClusterSpec)) *chev2.CheCluster {
	cheCluster := &chev2.CheCluster{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "eclipse-che",
			Namespace: "eclipse-che",
		},
	}

	if mutate != nil {
		mutate(&cheCluster.Spec)
	}

	return cheCluster
}

func flavorKey() types.NamespacedName {
	return types.NamespacedName{Name: defaults.GetCheFlavor(), Namespace: "eclipse-che"}
}

// addOutsideMetadata adds an annotation and a finalizer to the object in the cluster, as another tool would do.
// Both are lost if the object is deleted and re-created from the blueprint, so checking them afterwards
// shows that the object was updated in place.
func addOutsideMetadata(key types.NamespacedName, obj client.Object) {
	Expect(test.ExpectFound(key, obj)).To(Succeed())

	annotations := obj.GetAnnotations()
	if annotations == nil {
		annotations = map[string]string{}
	}

	annotations["outside-key"] = "outside-value"
	obj.SetAnnotations(annotations)
	obj.SetFinalizers(append(obj.GetFinalizers(), "example.com/outside-finalizer"))

	Expect(clusterapi.Get().Client.Update(context.TODO(), obj)).To(Succeed())
}

func expectOutsideMetadata(obj client.Object) {
	Expect(obj.GetAnnotations()).To(HaveKeyWithValue("outside-key", "outside-value"))
	Expect(obj.GetFinalizers()).To(ContainElement("example.com/outside-finalizer"))
}

var _ = Describe("EndpointReconciler on OpenShift", func() {
	var reconciler *EndpointReconciler

	BeforeEach(func() {
		test.StartOn(infrastructure.OpenShiftV4)
		reconciler = NewReconciler()
	})

	It("syncs Service and Route with the gateway backend", func() {
		cheCtx := test.NewCheContextBuilder().
			WithCheCluster(cheCluster(func(spec *chev2.CheClusterSpec) {
				spec.Networking.Domain = "test-domain"
			})).
			Build()

		Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

		// Service che-host fronts the che server
		service := &corev1.Service{}
		key := types.NamespacedName{Name: constants.CheServiceName, Namespace: "eclipse-che"}
		Expect(test.ExpectFound(key, service)).To(Succeed())
		Expect(service.Spec.Ports).To(HaveLen(1))
		Expect(service.Spec.Ports[0].Name).To(Equal("http"))
		Expect(service.Spec.Ports[0].Port).To(Equal(constants.DefaultServerPort))
		Expect(service.Spec.Ports[0].TargetPort).To(Equal(intstr.FromInt32(constants.DefaultServerPort)))

		// Route exposes the gateway at the root path
		route := &routev1.Route{}
		Expect(test.ExpectFound(flavorKey(), route)).To(Succeed())
		Expect(route.Spec.To.Name).To(Equal(gateway.GatewayServiceName))
		Expect(route.Spec.Path).To(Equal("/"))
		Expect(route.Spec.Port.TargetPort.IntVal).To(Equal(constants.DefaultServerPort))
		Expect(route.Spec.TLS.Termination).To(Equal(routev1.TLSTerminationEdge))
		Expect(route.Spec.TLS.InsecureEdgeTerminationPolicy).To(Equal(routev1.InsecureEdgeTerminationPolicyRedirect))

		// host is built from the domain and the hardcoded product prefix
		Expect(route.Spec.Host).To(Equal(fmt.Sprintf("%s.test-domain", reconciler.getDefaultHostPrefix())))
		Expect(cheCtx.CheHost).To(Equal(route.Spec.Host))
	})

	It("adds metrics port to the Service when metrics is enabled", func() {
		cheCtx := test.NewCheContextBuilder().
			WithCheCluster(cheCluster(func(spec *chev2.CheClusterSpec) {
				spec.Components.Metrics.Enable = true
				spec.Networking.Domain = "test-domain"
			})).
			Build()

		Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

		service := &corev1.Service{}
		key := types.NamespacedName{Name: constants.CheServiceName, Namespace: "eclipse-che"}
		Expect(test.ExpectFound(key, service)).To(Succeed())
		Expect(service.Spec.Ports).To(HaveLen(2))
		Expect(service.Spec.Ports[0].Name).To(Equal("http"))
		Expect(service.Spec.Ports[0].Port).To(Equal(constants.DefaultServerPort))
		Expect(service.Spec.Ports[1].Name).To(Equal("metrics"))
		Expect(service.Spec.Ports[1].Port).To(Equal(metricsPort))
		Expect(service.Spec.Ports[1].TargetPort).To(Equal(intstr.FromInt32(metricsPort)))
	})

	It("adds debug port to the Service when debug is enabled", func() {
		cheCtx := test.NewCheContextBuilder().
			WithCheCluster(cheCluster(func(spec *chev2.CheClusterSpec) {
				spec.Components.CheServer.Debug = ptr.To(true)
				spec.Networking.Domain = "test-domain"
			})).
			Build()

		Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

		service := &corev1.Service{}
		key := types.NamespacedName{Name: constants.CheServiceName, Namespace: "eclipse-che"}
		Expect(test.ExpectFound(key, service)).To(Succeed())
		Expect(service.Spec.Ports).To(HaveLen(2))
		Expect(service.Spec.Ports[1].Name).To(Equal("debug"))
		Expect(service.Spec.Ports[1].Port).To(Equal(debugPort))
		Expect(service.Spec.Ports[1].TargetPort).To(Equal(intstr.FromInt32(debugPort)))
	})

	It("adds metrics and debug ports to the Service in order when both are enabled", func() {
		cheCtx := test.NewCheContextBuilder().
			WithCheCluster(cheCluster(func(spec *chev2.CheClusterSpec) {
				spec.Components.Metrics.Enable = true
				spec.Components.CheServer.Debug = ptr.To(true)
				spec.Networking.Domain = "test-domain"
			})).
			Build()

		Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

		service := &corev1.Service{}
		key := types.NamespacedName{Name: constants.CheServiceName, Namespace: "eclipse-che"}
		Expect(test.ExpectFound(key, service)).To(Succeed())
		Expect(service.Spec.Ports).To(HaveLen(3))
		Expect(service.Spec.Ports[0].Name).To(Equal("http"))
		Expect(service.Spec.Ports[1].Name).To(Equal("metrics"))
		Expect(service.Spec.Ports[2].Name).To(Equal("debug"))
	})

	It("removes metrics and debug ports from the Service when they are disabled", func() {
		cheCtx := test.NewCheContextBuilder().
			WithCheCluster(cheCluster(func(spec *chev2.CheClusterSpec) {
				spec.Components.Metrics.Enable = true
				spec.Components.CheServer.Debug = ptr.To(true)
				spec.Networking.Domain = "test-domain"
			})).
			Build()

		Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

		service := &corev1.Service{}
		key := types.NamespacedName{Name: constants.CheServiceName, Namespace: "eclipse-che"}
		Expect(test.ExpectFound(key, service)).To(Succeed())
		Expect(service.Spec.Ports).To(HaveLen(3))

		cheCtx.CheCluster.Spec.Components.Metrics.Enable = false
		cheCtx.CheCluster.Spec.Components.CheServer.Debug = ptr.To(false)

		Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

		service = &corev1.Service{}
		Expect(test.ExpectFound(key, service)).To(Succeed())
		Expect(service.Spec.Ports).To(HaveLen(1))
		Expect(service.Spec.Ports[0].Name).To(Equal("http"))
	})

	It("updates the Route host in place when the hostname changes", func() {
		cheCtx := test.NewCheContextBuilder().
			WithCheCluster(cheCluster(func(spec *chev2.CheClusterSpec) {
				spec.Networking.Hostname = "host-1"
			})).
			Build()

		Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

		addOutsideMetadata(flavorKey(), &routev1.Route{})

		cheCtx.CheCluster.Spec.Networking.Hostname = "host-2"

		Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

		route := &routev1.Route{}
		Expect(test.ExpectFound(flavorKey(), route)).To(Succeed())
		Expect(route.Spec.Host).To(Equal("host-2"))
		Expect(cheCtx.CheHost).To(Equal("host-2"))
		expectOutsideMetadata(route)
	})

	It("prefers custom hostname over domain", func() {
		cheCtx := test.NewCheContextBuilder().
			WithCheCluster(cheCluster(func(spec *chev2.CheClusterSpec) {
				spec.Networking.Hostname = "custom-host"
				spec.Networking.Domain = "test-domain"
			})).
			Build()

		Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

		route := &routev1.Route{}
		Expect(test.ExpectFound(flavorKey(), route)).To(Succeed())
		Expect(route.Spec.Host).To(Equal("custom-host"))
		Expect(cheCtx.CheHost).To(Equal("custom-host"))
	})

	It("applies custom labels and annotations to the Route", func() {
		cheCtx := test.NewCheContextBuilder().
			WithCheCluster(cheCluster(func(spec *chev2.CheClusterSpec) {
				spec.Networking.Domain = "test-domain"
				spec.Networking.Labels = map[string]string{"route": "one"}
				spec.Networking.Annotations = map[string]string{"a": "b"}
			})).
			Build()

		Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

		route := &routev1.Route{}
		Expect(test.ExpectFound(flavorKey(), route)).To(Succeed())
		Expect(route.Labels["route"]).To(Equal("one"))
		Expect(route.Annotations["a"]).To(Equal("b"))
	})

	It("keeps on the Route an annotation removed from the CheCluster", func() {
		cheCtx := test.NewCheContextBuilder().
			WithCheCluster(cheCluster(func(spec *chev2.CheClusterSpec) {
				spec.Networking.Domain = "test-domain"
				spec.Networking.Annotations = map[string]string{
					"kept-key":    "kept-value",
					"removed-key": "removed-value",
				}
			})).
			Build()

		Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

		route := &routev1.Route{}
		Expect(test.ExpectFound(flavorKey(), route)).To(Succeed())
		Expect(route.Annotations).To(HaveKey("removed-key"))

		delete(cheCtx.CheCluster.Spec.Networking.Annotations, "removed-key")

		Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

		route = &routev1.Route{}
		Expect(test.ExpectFound(flavorKey(), route)).To(Succeed())
		Expect(route.Annotations).To(HaveKeyWithValue("kept-key", "kept-value"))
		Expect(route.Annotations).To(HaveKeyWithValue("removed-key", "removed-value"))
	})

	It("recovers the domain from an existing Route", func() {
		existingRoute := &routev1.Route{
			ObjectMeta: metav1.ObjectMeta{
				Name:      defaults.GetCheFlavor(),
				Namespace: "eclipse-che",
			},
			Spec: routev1.RouteSpec{
				Host: "che-existing.openshift.example.com",
			},
		}

		cheCtx := test.NewCheContextBuilder().
			WithCheCluster(cheCluster(nil)).
			WithObjects(existingRoute).
			Build()

		Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

		route := &routev1.Route{}
		Expect(test.ExpectFound(flavorKey(), route)).To(Succeed())
		Expect(route.Spec.Host).To(Equal(fmt.Sprintf("%s.openshift.example.com", reconciler.getDefaultHostPrefix())))
	})

	It("is not done while the Route has no host", func() {
		cheCtx := test.NewCheContextBuilder().
			WithCheCluster(cheCluster(nil)).
			Build()

		_, done, err := reconciler.Reconcile(cheCtx)
		Expect(done).To(BeFalse())

		var notReadyErr *cheerrors.NotReadyError
		Expect(errors.As(err, &notReadyErr)).To(BeTrue())

		route := &routev1.Route{}
		Expect(test.ExpectFound(flavorKey(), route)).To(Succeed())
	})

	It("sets Route TLS key and certificate from the custom TLS secret", func() {
		tlsSecret := &corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "custom-tls-secret",
				Namespace: "eclipse-che",
			},
			Data: map[string][]byte{
				"tls.key": []byte("key"),
				"tls.crt": []byte("crt"),
			},
		}

		cheCtx := test.NewCheContextBuilder().
			WithCheCluster(cheCluster(func(spec *chev2.CheClusterSpec) {
				spec.Networking.Domain = "test-domain"
				spec.Networking.TlsSecretName = "custom-tls-secret"
			})).
			WithObjects(tlsSecret).
			Build()

		Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

		route := &routev1.Route{}
		Expect(test.ExpectFound(flavorKey(), route)).To(Succeed())
		Expect(route.Spec.TLS.Key).To(Equal("key"))
		Expect(route.Spec.TLS.Certificate).To(Equal("crt"))
	})

	It("fails when the custom TLS secret is missing", func() {
		cheCtx := test.NewCheContextBuilder().
			WithCheCluster(cheCluster(func(spec *chev2.CheClusterSpec) {
				spec.Networking.Domain = "test-domain"
				spec.Networking.TlsSecretName = "missing-tls-secret"
			})).
			Build()

		_, _, err := reconciler.Reconcile(cheCtx)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("missing-tls-secret"))
	})
})

var _ = Describe("EndpointReconciler on Kubernetes", func() {
	var reconciler *EndpointReconciler

	BeforeEach(func() {
		test.StartOn(infrastructure.Kubernetes)
		reconciler = NewReconciler()
	})

	It("syncs Service and Ingress with the gateway backend", func() {
		cheCtx := test.NewCheContextBuilder().
			WithCheCluster(cheCluster(func(spec *chev2.CheClusterSpec) {
				spec.Networking.Hostname = "test-host"
			})).
			Build()

		Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

		Expect(test.ExpectFound(types.NamespacedName{Name: constants.CheServiceName, Namespace: "eclipse-che"}, &corev1.Service{})).To(Succeed())

		ingress := &networking.Ingress{}
		Expect(test.ExpectFound(flavorKey(), ingress)).To(Succeed())
		Expect(ingress.Spec.Rules).To(HaveLen(1))
		Expect(ingress.Spec.Rules[0].Host).To(Equal("test-host"))
		Expect(ingress.Spec.Rules[0].HTTP.Paths).To(HaveLen(1))
		Expect(ingress.Spec.Rules[0].HTTP.Paths[0].Backend.Service.Name).To(Equal(gateway.GatewayServiceName))
		Expect(ingress.Spec.Rules[0].HTTP.Paths[0].Backend.Service.Port.Number).To(Equal(constants.DefaultServerPort))
		Expect(ingress.Spec.Rules[0].HTTP.Paths[0].Path).To(Equal("/"))
		Expect(ingress.Spec.TLS).To(HaveLen(1))
		Expect(ingress.Spec.TLS[0].Hosts).To(Equal([]string{"test-host"}))
		Expect(cheCtx.CheHost).To(Equal("test-host"))
	})

	It("falls back to domain when hostname is empty", func() {
		cheCtx := test.NewCheContextBuilder().
			WithCheCluster(cheCluster(func(spec *chev2.CheClusterSpec) {
				spec.Networking.Domain = "test-domain"
			})).
			Build()

		Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

		ingress := &networking.Ingress{}
		Expect(test.ExpectFound(flavorKey(), ingress)).To(Succeed())
		Expect(ingress.Spec.Rules[0].Host).To(Equal("test-domain"))
	})

	It("applies default nginx annotations when no custom annotations are set", func() {
		cheCtx := test.NewCheContextBuilder().
			WithCheCluster(cheCluster(func(spec *chev2.CheClusterSpec) {
				spec.Networking.Hostname = "test-host"
			})).
			Build()

		Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

		ingress := &networking.Ingress{}
		Expect(test.ExpectFound(flavorKey(), ingress)).To(Succeed())
		Expect(ingress.Annotations).ToNot(BeEmpty())
		Expect(ingress.Annotations["nginx.org/websocket-services"]).To(Equal(gateway.GatewayServiceName))
		Expect(ingress.Annotations["nginx.ingress.kubernetes.io/proxy-buffer-size"]).To(Equal("16k"))
		Expect(ingress.Annotations["nginx.ingress.kubernetes.io/proxy-read-timeout"]).To(Equal("3600"))
	})

	It("prefers custom annotations over the defaults", func() {
		cheCtx := test.NewCheContextBuilder().
			WithCheCluster(cheCluster(func(spec *chev2.CheClusterSpec) {
				spec.Networking.Hostname = "test-host"
				spec.Networking.Annotations = map[string]string{"annotation-key": "annotation-value"}
			})).
			Build()

		Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

		ingress := &networking.Ingress{}
		Expect(test.ExpectFound(flavorKey(), ingress)).To(Succeed())
		Expect(ingress.Annotations["annotation-key"]).To(Equal("annotation-value"))
		Expect(ingress.Annotations).ToNot(HaveKey("nginx.org/websocket-services"))
	})

	It("keeps on the Ingress an annotation removed from the CheCluster", func() {
		cheCtx := test.NewCheContextBuilder().
			WithCheCluster(cheCluster(func(spec *chev2.CheClusterSpec) {
				spec.Networking.Hostname = "test-host"
				spec.Networking.IngressClassName = "nginx"
				spec.Networking.Annotations = map[string]string{
					"kept-key":    "kept-value",
					"removed-key": "removed-value",
				}
			})).
			Build()

		Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

		ingress := &networking.Ingress{}
		Expect(test.ExpectFound(flavorKey(), ingress)).To(Succeed())
		Expect(ingress.Annotations).To(HaveKey("removed-key"))

		delete(cheCtx.CheCluster.Spec.Networking.Annotations, "removed-key")

		Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

		ingress = &networking.Ingress{}
		Expect(test.ExpectFound(flavorKey(), ingress)).To(Succeed())
		Expect(ingress.Annotations).To(HaveKeyWithValue("kept-key", "kept-value"))
		Expect(ingress.Annotations).To(HaveKeyWithValue("removed-key", "removed-value"))
	})

	It("updates the Ingress host in place when the hostname changes", func() {
		cheCtx := test.NewCheContextBuilder().
			WithCheCluster(cheCluster(func(spec *chev2.CheClusterSpec) {
				spec.Networking.Hostname = "host-1"
			})).
			Build()

		Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

		addOutsideMetadata(flavorKey(), &networking.Ingress{})

		cheCtx.CheCluster.Spec.Networking.Hostname = "host-2"

		Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

		ingress := &networking.Ingress{}
		Expect(test.ExpectFound(flavorKey(), ingress)).To(Succeed())
		Expect(ingress.Spec.Rules[0].Host).To(Equal("host-2"))
		Expect(ingress.Spec.TLS[0].Hosts).To(Equal([]string{"host-2"}))
		Expect(cheCtx.CheHost).To(Equal("host-2"))
		expectOutsideMetadata(ingress)
	})

	It("moves the ingress class annotation into the IngressClassName field", func() {
		cheCtx := test.NewCheContextBuilder().
			WithCheCluster(cheCluster(func(spec *chev2.CheClusterSpec) {
				spec.Networking.Hostname = "test-host"
				spec.Networking.Annotations = map[string]string{"kubernetes.io/ingress.class": "nginx"}
			})).
			Build()

		Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

		ingress := &networking.Ingress{}
		Expect(test.ExpectFound(flavorKey(), ingress)).To(Succeed())
		Expect(ingress.Spec.IngressClassName).To(Equal(ptr.To("nginx")))
		Expect(ingress.Annotations).ToNot(HaveKey("kubernetes.io/ingress.class"))
	})

	It("keeps the explicit IngressClassName when set", func() {
		cheCtx := test.NewCheContextBuilder().
			WithCheCluster(cheCluster(func(spec *chev2.CheClusterSpec) {
				spec.Networking.Hostname = "test-host"
				spec.Networking.IngressClassName = "nginx"
			})).
			Build()

		Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

		ingress := &networking.Ingress{}
		Expect(test.ExpectFound(flavorKey(), ingress)).To(Succeed())
		Expect(ingress.Spec.IngressClassName).To(Equal(ptr.To("nginx")))
	})

	It("leaves the IngressClassName unset when neither the spec field nor the annotation configures it", func() {
		cheCtx := test.NewCheContextBuilder().
			WithCheCluster(cheCluster(func(spec *chev2.CheClusterSpec) {
				spec.Networking.Hostname = "test-host"
				spec.Networking.Annotations = map[string]string{"custom": "annotation"}
			})).
			Build()

		Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

		ingress := &networking.Ingress{}
		Expect(test.ExpectFound(flavorKey(), ingress)).To(Succeed())
		Expect(ingress.Spec.IngressClassName).To(BeNil())
	})

	It("is not done when no host can be resolved", func() {
		cheCtx := test.NewCheContextBuilder().
			WithCheCluster(cheCluster(nil)).
			Build()

		_, done, err := reconciler.Reconcile(cheCtx)
		Expect(done).To(BeFalse())

		var notReadyErr *cheerrors.NotReadyError
		Expect(errors.As(err, &notReadyErr)).To(BeTrue())
	})
})

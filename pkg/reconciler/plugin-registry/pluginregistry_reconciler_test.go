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

package pluginregistry

import (
	chev2 "github.com/eclipse-che/che-operator/api/v2"
	"github.com/eclipse-che/che-operator/pkg/common/chelabels"
	"github.com/eclipse-che/che-operator/pkg/common/chetypes"
	"github.com/eclipse-che/che-operator/pkg/common/infrastructure"
	"github.com/eclipse-che/che-operator/pkg/common/test"
	"github.com/eclipse-che/che-operator/pkg/deploy/gateway"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/utils/ptr"
)

func internalPluginRegistryCheCluster() *chev2.CheCluster {
	return &chev2.CheCluster{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "eclipse-che",
			Namespace: "eclipse-che",
		},
		Spec: chev2.CheClusterSpec{
			Components: chev2.CheClusterComponents{
				PluginRegistry: chev2.PluginRegistry{
					OpenVSXURL: new(""),
				},
			},
		},
	}
}

func externalOpenVSXCheCluster() *chev2.CheCluster {
	return &chev2.CheCluster{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "eclipse-che",
			Namespace: "eclipse-che",
		},
		Spec: chev2.CheClusterSpec{
			Components: chev2.CheClusterComponents{
				PluginRegistry: chev2.PluginRegistry{
					OpenVSXURL: new("https://openvsx.org"),
				},
			},
		},
	}
}

var _ = Describe("Plugin Registry Reconciler", func() {
	var (
		cheCtx     *chetypes.CheContext
		reconciler *PluginRegistryReconciler
	)

	BeforeEach(func() {
		test.StartOn(infrastructure.OpenShiftV4)

		reconciler = NewReconciler()
	})

	Context("Reconcile", func() {
		When("the internal plugin registry is enabled", func() {
			BeforeEach(func() {
				cheCtx = test.NewCheContextBuilder().WithCheCluster(internalPluginRegistryCheCluster()).Build()
			})

			It("should create all objects", func() {
				Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

				key := types.NamespacedName{Name: componentName, Namespace: "eclipse-che"}
				gatewayConfigKey := types.NamespacedName{
					Name:      gateway.GatewayConfigMapNamePrefix + componentName,
					Namespace: "eclipse-che",
				}

				Expect(test.ExpectFound(key, &corev1.Service{})).To(Succeed())
				Expect(test.ExpectFound(key, &corev1.ConfigMap{})).To(Succeed())
				Expect(test.ExpectFound(key, &appsv1.Deployment{})).To(Succeed())
				Expect(test.ExpectFound(gatewayConfigKey, &corev1.ConfigMap{})).To(Succeed())
			})

			It("should set the plugin registry URL in the status", func() {
				Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

				Expect(cheCtx.CheCluster.Status.PluginRegistryURL).To(Equal("https://che-host/" + componentName + "/v3"))
			})

			It("should label all objects with the component name", func() {
				Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

				key := types.NamespacedName{Name: componentName, Namespace: "eclipse-che"}

				configMap := &corev1.ConfigMap{}
				Expect(test.ExpectFound(key, configMap)).To(Succeed())
				Expect(configMap.Labels).To(Equal(chelabels.GetStandardLabels(componentName)))

				service := &corev1.Service{}
				Expect(test.ExpectFound(key, service)).To(Succeed())
				Expect(service.Labels).To(Equal(chelabels.GetStandardLabels(componentName)))
			})

			It("should provision the plugin registry ConfigMap data", func() {
				Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

				configMap := &corev1.ConfigMap{}
				Expect(test.ExpectFound(types.NamespacedName{Name: componentName, Namespace: "eclipse-che"}, configMap)).To(Succeed())

				Expect(configMap.Data).To(Equal(map[string]string{
					"CHE_SIDECAR_CONTAINERS_REGISTRY_URL":          cheCtx.CheCluster.Spec.ContainerRegistry.Hostname,
					"CHE_SIDECAR_CONTAINERS_REGISTRY_ORGANIZATION": cheCtx.CheCluster.Spec.ContainerRegistry.Organization,
					"CHE_PLUGIN_REGISTRY_URL":                      "https://che-host/" + componentName + "/v3",
					"CHE_PLUGIN_REGISTRY_INTERNAL_URL":             "http://" + componentName + ".eclipse-che.svc:8080",
					"START_OPENVSX":                                "true",
				}))
			})

			It("should expose the component through the gateway", func() {
				Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

				gatewayConfigKey := types.NamespacedName{
					Name:      gateway.GatewayConfigMapNamePrefix + componentName,
					Namespace: "eclipse-che",
				}

				configMap := &corev1.ConfigMap{}
				Expect(test.ExpectFound(gatewayConfigKey, configMap)).To(Succeed())
				Expect(configMap.Data).To(HaveKey(componentName + ".yml"))
			})

			It("should select the deployment pods from the service", func() {
				Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

				key := types.NamespacedName{Name: componentName, Namespace: "eclipse-che"}

				service := &corev1.Service{}
				Expect(test.ExpectFound(key, service)).To(Succeed())

				deployment := &appsv1.Deployment{}
				Expect(test.ExpectFound(key, deployment)).To(Succeed())

				for key, value := range service.Spec.Selector {
					Expect(deployment.Spec.Template.Labels).To(HaveKeyWithValue(key, value))
				}
			})
		})

		When("an external OpenVSX registry is configured", func() {
			BeforeEach(func() {
				cheCtx = test.NewCheContextBuilder().WithCheCluster(externalOpenVSXCheCluster()).Build()
			})

			It("should not create any object", func() {
				Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

				key := types.NamespacedName{Name: componentName, Namespace: "eclipse-che"}
				gatewayConfigKey := types.NamespacedName{
					Name:      gateway.GatewayConfigMapNamePrefix + componentName,
					Namespace: "eclipse-che",
				}

				Expect(test.ExpectNotFound(key, &corev1.Service{})).To(Succeed())
				Expect(test.ExpectNotFound(key, &corev1.ConfigMap{})).To(Succeed())
				Expect(test.ExpectNotFound(key, &appsv1.Deployment{})).To(Succeed())
				Expect(test.ExpectNotFound(gatewayConfigKey, &corev1.ConfigMap{})).To(Succeed())
				Expect(cheCtx.CheCluster.Status.PluginRegistryURL).To(BeEmpty())
			})

			It("should delete previously created objects", func() {
				Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

				cheCtx.CheCluster.Spec.Components.PluginRegistry.OpenVSXURL = ptr.To("")
				Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

				key := types.NamespacedName{Name: componentName, Namespace: "eclipse-che"}
				Expect(test.ExpectFound(key, &corev1.Service{})).To(Succeed())
				Expect(test.ExpectFound(key, &appsv1.Deployment{})).To(Succeed())

				cheCtx.CheCluster.Spec.Components.PluginRegistry.OpenVSXURL = ptr.To("https://openvsx.org")
				Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

				Expect(test.ExpectNotFound(key, &corev1.Service{})).To(Succeed())
				Expect(test.ExpectNotFound(key, &corev1.ConfigMap{})).To(Succeed())
				Expect(test.ExpectNotFound(key, &appsv1.Deployment{})).To(Succeed())
				Expect(cheCtx.CheCluster.Status.PluginRegistryURL).To(BeEmpty())
			})
		})
	})
})

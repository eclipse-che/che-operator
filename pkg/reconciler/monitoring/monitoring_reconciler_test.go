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

package monitoring

import (
	"fmt"

	chev2 "github.com/eclipse-che/che-operator/api/v2"
	"github.com/eclipse-che/che-operator/pkg/common/chetypes"
	"github.com/eclipse-che/che-operator/pkg/common/infrastructure"
	defaults "github.com/eclipse-che/che-operator/pkg/common/operator-defaults"
	"github.com/eclipse-che/che-operator/pkg/common/test"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	monitoringv1 "github.com/prometheus-operator/prometheus-operator/pkg/apis/monitoring/v1"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

var _ = Describe("Metrics Reconciler", func() {
	var (
		cheCtx     *chetypes.CheContext
		reconciler *MetricsReconciler
	)

	setup := func(metricsEnabled bool, objects ...client.Object) {
		test.StartOn(infrastructure.OpenShiftV4)

		cheCluster := &chev2.CheCluster{
			ObjectMeta: metav1.ObjectMeta{
				Namespace: "eclipse-che",
				Name:      "eclipse-che",
			},
			Spec: chev2.CheClusterSpec{
				Components: chev2.CheClusterComponents{
					Metrics: chev2.ServerMetrics{Enable: metricsEnabled},
				},
			},
		}

		namespace := &corev1.Namespace{
			ObjectMeta: metav1.ObjectMeta{
				Name: "eclipse-che",
			},
		}

		cheCtx = test.NewCheContextBuilder().
			WithCheCluster(cheCluster).
			WithObjects(append([]client.Object{namespace}, objects...)...).
			Build()

		reconciler = NewMetricsReconciler()
	}

	cheServerResourceNames := func() (roleName, roleBindingName, serviceMonitorName string) {
		cheFlavor := defaults.GetCheFlavor()
		return fmt.Sprintf(cheServerPrometheusRoleNameTemplate, cheFlavor),
			fmt.Sprintf(cheServerPrometheusRoleBindingNameTemplate, cheFlavor),
			cheFlavor
	}

	expectCheServerResources := func(found bool) {
		roleName, roleBindingName, serviceMonitorName := cheServerResourceNames()
		key := func(name string) types.NamespacedName {
			return types.NamespacedName{Name: name, Namespace: "eclipse-che"}
		}

		if found {
			Expect(test.ExpectFound(key(roleName), &rbacv1.Role{})).To(Succeed())
			Expect(test.ExpectFound(key(roleBindingName), &rbacv1.RoleBinding{})).To(Succeed())
			Expect(test.ExpectFound(key(serviceMonitorName), &monitoringv1.ServiceMonitor{})).To(Succeed())
		} else {
			Expect(test.ExpectNotFound(key(roleName), &rbacv1.Role{})).To(Succeed())
			Expect(test.ExpectNotFound(key(roleBindingName), &rbacv1.RoleBinding{})).To(Succeed())
			Expect(test.ExpectNotFound(key(serviceMonitorName), &monitoringv1.ServiceMonitor{})).To(Succeed())
		}
	}

	When("metrics is enabled", func() {
		BeforeEach(func() {
			setup(true)
		})

		It("should create DWO and Che server resources", func() {
			Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

			func() {
				Expect(test.ExpectFound(types.NamespacedName{Name: dwoPrometheusRoleName, Namespace: "openshift-operators"}, &rbacv1.Role{})).To(Succeed())
				Expect(test.ExpectFound(types.NamespacedName{Name: dwoPrometheusRoleBindingName, Namespace: "openshift-operators"}, &rbacv1.RoleBinding{})).To(Succeed())
				Expect(test.ExpectFound(types.NamespacedName{Name: dwoServiceMonitorName, Namespace: "eclipse-che"}, &monitoringv1.ServiceMonitor{})).To(Succeed())
			}()
			expectCheServerResources(true)
		})

		It("should label the Che namespace for cluster monitoring", func() {
			Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

			ns := &corev1.Namespace{}
			Expect(test.ExpectFound(types.NamespacedName{Name: "eclipse-che"}, ns)).To(Succeed())
			Expect(ns.Labels).To(HaveKeyWithValue(openshiftMonitoringLabel, "true"))
		})

		It("should be idempotent", func() {
			Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())
			Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

			func() {
				Expect(test.ExpectFound(types.NamespacedName{Name: dwoPrometheusRoleName, Namespace: "openshift-operators"}, &rbacv1.Role{})).To(Succeed())
				Expect(test.ExpectFound(types.NamespacedName{Name: dwoPrometheusRoleBindingName, Namespace: "openshift-operators"}, &rbacv1.RoleBinding{})).To(Succeed())
				Expect(test.ExpectFound(types.NamespacedName{Name: dwoServiceMonitorName, Namespace: "eclipse-che"}, &monitoringv1.ServiceMonitor{})).To(Succeed())
			}()
			expectCheServerResources(true)
		})
	})

	When("metrics is disabled", func() {
		BeforeEach(func() {
			setup(false)
		})

		It("should create DWO resources but not Che server resources", func() {
			Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

			func() {
				Expect(test.ExpectFound(types.NamespacedName{Name: dwoPrometheusRoleName, Namespace: "openshift-operators"}, &rbacv1.Role{})).To(Succeed())
				Expect(test.ExpectFound(types.NamespacedName{Name: dwoPrometheusRoleBindingName, Namespace: "openshift-operators"}, &rbacv1.RoleBinding{})).To(Succeed())
				Expect(test.ExpectFound(types.NamespacedName{Name: dwoServiceMonitorName, Namespace: "eclipse-che"}, &monitoringv1.ServiceMonitor{})).To(Succeed())
			}()
			expectCheServerResources(false)
		})
	})

	When("an existing ServiceMonitor has a custom scrape interval", func() {
		BeforeEach(func() {
			existingServiceMonitor := &monitoringv1.ServiceMonitor{
				ObjectMeta: metav1.ObjectMeta{
					Namespace: "eclipse-che",
					Name:      defaults.GetCheFlavor(),
				},
				Spec: monitoringv1.ServiceMonitorSpec{
					Endpoints: []monitoringv1.Endpoint{
						{
							Interval: "30s",
							Scheme:   "http",
							Port:     metricsPortName,
						},
					},
				},
			}

			setup(true, existingServiceMonitor)
		})

		It("should preserve the scrape interval", func() {
			Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

			sm := &monitoringv1.ServiceMonitor{}
			Expect(test.ExpectFound(types.NamespacedName{Name: defaults.GetCheFlavor(), Namespace: "eclipse-che"}, sm)).To(Succeed())
			Expect(sm.Spec.Endpoints[0].Interval).To(Equal(monitoringv1.Duration("30s")))
		})
	})

	Context("Finalize", func() {
		BeforeEach(func() {
			setup(true)
		})

		It("should delete all provisioned resources", func() {
			Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

			Expect(test.ExpectFound(types.NamespacedName{Name: dwoPrometheusRoleName, Namespace: "openshift-operators"}, &rbacv1.Role{})).To(Succeed())
			Expect(test.ExpectFound(types.NamespacedName{Name: dwoPrometheusRoleBindingName, Namespace: "openshift-operators"}, &rbacv1.RoleBinding{})).To(Succeed())
			Expect(test.ExpectFound(types.NamespacedName{Name: dwoServiceMonitorName, Namespace: "eclipse-che"}, &monitoringv1.ServiceMonitor{})).To(Succeed())
			expectCheServerResources(true)

			Expect(reconciler.Finalize(cheCtx)).To(Succeed())

			Expect(test.ExpectNotFound(types.NamespacedName{Name: dwoPrometheusRoleName, Namespace: "openshift-operators"}, &rbacv1.Role{})).To(Succeed())
			Expect(test.ExpectNotFound(types.NamespacedName{Name: dwoPrometheusRoleBindingName, Namespace: "openshift-operators"}, &rbacv1.RoleBinding{})).To(Succeed())
			Expect(test.ExpectNotFound(types.NamespacedName{Name: dwoServiceMonitorName, Namespace: "eclipse-che"}, &monitoringv1.ServiceMonitor{})).To(Succeed())

			expectCheServerResources(false)
		})
	})
})

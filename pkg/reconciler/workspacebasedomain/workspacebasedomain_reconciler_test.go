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

package workspacebasedomain

import (
	chev2 "github.com/eclipse-che/che-operator/api/v2"
	"github.com/eclipse-che/che-operator/pkg/common/chetypes"
	"github.com/eclipse-che/che-operator/pkg/common/infrastructure"
	"github.com/eclipse-che/che-operator/pkg/common/test"
	"github.com/eclipse-che/che-operator/pkg/provision/resources"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	configv1 "github.com/openshift/api/config/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
)

var _ = Describe("WorkspaceBaseDomainReconciler", func() {
	var (
		cheCtx     *chetypes.CheContext
		reconciler *WorkspaceBaseDomainReconciler
	)

	BeforeEach(func() {
		reconciler = NewReconciler()
	})

	Describe("Reconcile", func() {
		When("the Networking domain is specified", func() {
			BeforeEach(func() {
				test.StartOn(infrastructure.OpenShiftV4)

				cheCtx = test.NewCheContextBuilder().
					WithCheCluster(&chev2.CheCluster{
						ObjectMeta: metav1.ObjectMeta{
							Namespace: "eclipse-che",
							Name:      "eclipse-che",
						},
						Spec: chev2.CheClusterSpec{
							Networking: chev2.CheClusterSpecNetworking{
								Domain: "my-domain.com",
							},
						},
					}).
					Build()
			})

			It("should use the Networking domain", func() {
				Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())
				Expect(cheCtx.CheCluster.Status.WorkspaceBaseDomain).To(Equal("my-domain.com"))
			})
		})

		When("the extra property domain suffix is specified", func() {
			BeforeEach(func() {
				test.StartOn(infrastructure.OpenShiftV4)

				cheCtx = test.NewCheContextBuilder().
					WithCheCluster(&chev2.CheCluster{
						ObjectMeta: metav1.ObjectMeta{
							Namespace: "eclipse-che",
							Name:      "eclipse-che",
						},
						Spec: chev2.CheClusterSpec{
							Networking: chev2.CheClusterSpecNetworking{
								Domain: "default-domain.com",
							},
							Components: chev2.CheClusterComponents{
								CheServer: chev2.CheServer{
									ExtraProperties: map[string]string{
										"CHE_INFRA_OPENSHIFT_ROUTE_HOST_DOMAIN__SUFFIX": "custom-domain.com",
									},
								},
							},
						},
					}).
					Build()
			})

			It("should prefer the extra property over the Networking domain", func() {
				Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())
				Expect(cheCtx.CheCluster.Status.WorkspaceBaseDomain).To(Equal("custom-domain.com"))
			})
		})

		When("the base domain is already set in the status", func() {
			BeforeEach(func() {
				test.StartOn(infrastructure.OpenShiftV4)

				cheCluster := &chev2.CheCluster{
					ObjectMeta: metav1.ObjectMeta{
						Namespace: "eclipse-che",
						Name:      "eclipse-che",
					},
					Spec: chev2.CheClusterSpec{
						Networking: chev2.CheClusterSpecNetworking{
							Domain: "new-domain.com",
						},
					},
				}
				cheCluster.Status.WorkspaceBaseDomain = "old-domain.com"

				cheCtx = test.NewCheContextBuilder().WithCheCluster(cheCluster).Build()
			})

			It("should update and persist the status", func() {
				Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

				cheCluster := &chev2.CheCluster{}
				key := types.NamespacedName{Name: "eclipse-che", Namespace: "eclipse-che"}
				Expect(test.ExpectFound(key, cheCluster)).To(Succeed())
				Expect(cheCluster.Status.WorkspaceBaseDomain).To(Equal("new-domain.com"))
			})
		})

		When("no domain is configured on Kubernetes", func() {
			BeforeEach(func() {
				test.StartOn(infrastructure.Kubernetes)

				cheCtx = test.NewCheContextBuilder().Build()
			})

			It("should not be done", func() {
				result, done, err := reconciler.Reconcile(cheCtx)
				Expect(result).To(Equal(reconcile.Result{}))
				Expect(err).To(HaveOccurred())
				Expect(done).To(BeFalse())
			})
		})

		When("the Ingress config is missing", func() {
			BeforeEach(func() {
				test.StartOn(infrastructure.OpenShiftV4)

				cheCtx = test.NewCheContextBuilder().Build()
			})

			It("should not be done", func() {
				result, done, err := reconciler.Reconcile(cheCtx)
				Expect(result).To(Equal(reconcile.Result{}))
				Expect(err).To(HaveOccurred())
				Expect(done).To(BeFalse())
			})
		})

		When("the Ingress config has neither the domain nor the apps domain set", func() {
			BeforeEach(func() {
				test.StartOn(infrastructure.OpenShiftV4)

				cheCtx = test.NewCheContextBuilder().
					WithObjects(&configv1.Ingress{
						TypeMeta: metav1.TypeMeta{
							Kind:       "Ingress",
							APIVersion: configv1.GroupVersion.String(),
						},
						ObjectMeta: metav1.ObjectMeta{
							Name: resources.IngressConfigResourceName,
						},
					}).
					Build()
			})

			It("should not be done", func() {
				result, done, err := reconciler.Reconcile(cheCtx)
				Expect(result).To(Equal(reconcile.Result{}))
				Expect(err).To(MatchError(ContainSubstring("both spec.appsDomain and spec.domain are empty")))
				Expect(done).To(BeFalse())
			})
		})

		When("the Ingress config is available", func() {
			BeforeEach(func() {
				test.StartOn(infrastructure.OpenShiftV4)

				cheCtx = test.NewCheContextBuilder().
					WithObjects(&configv1.Ingress{
						TypeMeta: metav1.TypeMeta{
							Kind:       "Ingress",
							APIVersion: configv1.GroupVersion.String(),
						},
						ObjectMeta: metav1.ObjectMeta{
							Name: resources.IngressConfigResourceName,
						},
						Spec: configv1.IngressSpec{
							Domain: "apps.cluster.example.com",
						},
					}).
					Build()
			})

			It("should use the Ingress config domain", func() {
				Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())
				Expect(cheCtx.CheCluster.Status.WorkspaceBaseDomain).To(Equal("apps.cluster.example.com"))
			})
		})

		When("the Ingress config has the apps domain set", func() {
			BeforeEach(func() {
				test.StartOn(infrastructure.OpenShiftV4)

				cheCtx = test.NewCheContextBuilder().
					WithObjects(&configv1.Ingress{
						TypeMeta: metav1.TypeMeta{
							Kind:       "Ingress",
							APIVersion: configv1.GroupVersion.String(),
						},
						ObjectMeta: metav1.ObjectMeta{
							Name: resources.IngressConfigResourceName,
						},
						Spec: configv1.IngressSpec{
							Domain:     "apps.cluster.example.com",
							AppsDomain: "apps.custom.example.com",
						},
					}).
					Build()
			})

			It("should prefer the apps domain over the domain", func() {
				Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())
				Expect(cheCtx.CheCluster.Status.WorkspaceBaseDomain).To(Equal("apps.custom.example.com"))
			})
		})

		When("both the Ingress config and the extra property are available", func() {
			BeforeEach(func() {
				test.StartOn(infrastructure.OpenShiftV4)

				cheCtx = test.NewCheContextBuilder().
					WithCheCluster(&chev2.CheCluster{
						ObjectMeta: metav1.ObjectMeta{
							Namespace: "eclipse-che",
							Name:      "eclipse-che",
						},
						Spec: chev2.CheClusterSpec{
							Components: chev2.CheClusterComponents{
								CheServer: chev2.CheServer{
									ExtraProperties: map[string]string{
										"CHE_INFRA_OPENSHIFT_ROUTE_HOST_DOMAIN__SUFFIX": "extra-domain.com",
									},
								},
							},
						},
					}).
					WithObjects(&configv1.Ingress{
						TypeMeta: metav1.TypeMeta{
							Kind:       "Ingress",
							APIVersion: configv1.GroupVersion.String(),
						},
						ObjectMeta: metav1.ObjectMeta{
							Name: resources.IngressConfigResourceName,
						},
						Spec: configv1.IngressSpec{
							Domain: "apps.cluster.example.com",
						},
					}).
					Build()
			})

			It("should prefer the extra property over the Ingress config", func() {
				Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())
				Expect(cheCtx.CheCluster.Status.WorkspaceBaseDomain).To(Equal("extra-domain.com"))
			})
		})
	})
})

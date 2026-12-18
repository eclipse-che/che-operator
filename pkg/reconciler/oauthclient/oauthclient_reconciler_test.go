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

package oauthclient

import (
	chev2 "github.com/eclipse-che/che-operator/api/v2"
	"github.com/eclipse-che/che-operator/pkg/common/chelabels"
	"github.com/eclipse-che/che-operator/pkg/common/chetypes"
	"github.com/eclipse-che/che-operator/pkg/common/constants"
	"github.com/eclipse-che/che-operator/pkg/common/infrastructure"
	defaults "github.com/eclipse-che/che-operator/pkg/common/operator-defaults"
	"github.com/eclipse-che/che-operator/pkg/common/test"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	oauth "github.com/openshift/api/oauth/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

var _ = Describe("OAuthClientReconciler", func() {
	var (
		cheCtx     *chetypes.CheContext
		reconciler *OAuthClientReconciler
	)

	BeforeEach(func() {
		test.StartOn(infrastructure.OpenShiftV4)
		reconciler = NewReconciler()
	})

	Context("Reconcile", func() {
		It("should create the OAuthClient with the default name and a generated secret", func() {
			cheCtx = test.NewCheContextBuilder().Build()

			Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

			oauthClient := &oauth.OAuthClient{}
			Expect(test.ExpectFound(types.NamespacedName{Name: "eclipse-che-client"}, oauthClient)).To(Succeed())
			Expect(oauthClient.Secret).NotTo(BeEmpty())
			Expect(oauthClient.RedirectURIs).To(Equal([]string{"https://che-host/oauth/callback"}))
			Expect(oauthClient.GrantMethod).To(Equal(oauth.GrantHandlerPrompt))
			Expect(oauthClient.Labels).To(Equal(chelabels.GetStandardLabels(defaults.GetCheFlavor())))

			secret := oauthClient.Secret

			Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())
			Expect(test.ExpectFound(types.NamespacedName{Name: "eclipse-che-client"}, oauthClient)).To(Succeed())
			Expect(oauthClient.Secret).To(Equal(secret))
		})

		It("should create the OAuthClient with a custom name", func() {
			cheCtx = test.NewCheContextBuilder().
				WithCheCluster(&chev2.CheCluster{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "eclipse-che",
						Namespace: "eclipse-che",
					},
					Spec: chev2.CheClusterSpec{
						Networking: chev2.CheClusterSpecNetworking{
							Auth: chev2.Auth{OAuthClientName: "test"},
						},
					},
				}).
				Build()

			Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

			Expect(test.ExpectFound(types.NamespacedName{Name: "test"}, &oauth.OAuthClient{})).To(Succeed())
		})

		It("should use the secret specified in the spec", func() {
			cheCtx = test.NewCheContextBuilder().
				WithCheCluster(&chev2.CheCluster{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "eclipse-che",
						Namespace: "eclipse-che",
					},
					Spec: chev2.CheClusterSpec{
						Networking: chev2.CheClusterSpecNetworking{
							Auth: chev2.Auth{OAuthSecret: "secret"},
						},
					},
				}).
				Build()

			Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

			oauthClient := &oauth.OAuthClient{}
			Expect(test.ExpectFound(types.NamespacedName{Name: "eclipse-che-client"}, oauthClient)).To(Succeed())
			Expect(oauthClient.Secret).To(Equal("secret"))
		})

		It("should sync the token timeouts", func() {
			cheCtx = test.NewCheContextBuilder().
				WithCheCluster(&chev2.CheCluster{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "eclipse-che",
						Namespace: "eclipse-che",
					},
					Spec: chev2.CheClusterSpec{
						Networking: chev2.CheClusterSpecNetworking{
							Auth: chev2.Auth{
								OAuthAccessTokenInactivityTimeoutSeconds: new(int32(10)),
								OAuthAccessTokenMaxAgeSeconds:            new(int32(20)),
							},
						},
					},
				}).
				Build()

			Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

			oauthClient := &oauth.OAuthClient{}
			Expect(test.ExpectFound(types.NamespacedName{Name: "eclipse-che-client"}, oauthClient)).To(Succeed())
			Expect(oauthClient.AccessTokenInactivityTimeoutSeconds).To(Equal(new(int32(10))))
			Expect(oauthClient.AccessTokenMaxAgeSeconds).To(Equal(new(int32(20))))
		})
	})

	Context("when the OAuthClient already exists", func() {
		It("should keep the existing secret when none is specified in the spec", func() {
			cheCtx = test.NewCheContextBuilder().
				WithCheCluster(&chev2.CheCluster{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "eclipse-che",
						Namespace: "eclipse-che",
					},
					Spec: chev2.CheClusterSpec{
						Networking: chev2.CheClusterSpecNetworking{
							Auth: chev2.Auth{OAuthClientName: "test"},
						},
					},
				}).
				WithObjects(&oauth.OAuthClient{
					TypeMeta: metav1.TypeMeta{
						Kind:       "OAuthClient",
						APIVersion: oauth.GroupVersion.String(),
					},
					ObjectMeta: metav1.ObjectMeta{
						Name:   "test",
						Labels: map[string]string{constants.KubernetesPartOfLabelKey: constants.CheEclipseOrg},
					},
					Secret:       "existing-secret",
					RedirectURIs: []string{"https://che-host/oauth/callback"},
					GrantMethod:  oauth.GrantHandlerPrompt,
				}).
				Build()

			Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

			oauthClient := &oauth.OAuthClient{}
			Expect(test.ExpectFound(types.NamespacedName{Name: "test"}, oauthClient)).To(Succeed())
			Expect(oauthClient.Secret).To(Equal("existing-secret"))
		})

		It("should update the secret when one is specified in the spec", func() {
			cheCtx = test.NewCheContextBuilder().
				WithCheCluster(&chev2.CheCluster{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "eclipse-che",
						Namespace: "eclipse-che",
					},
					Spec: chev2.CheClusterSpec{
						Networking: chev2.CheClusterSpecNetworking{
							Auth: chev2.Auth{
								OAuthClientName: "test",
								OAuthSecret:     "new-secret",
							},
						},
					},
				}).
				WithObjects(&oauth.OAuthClient{
					TypeMeta: metav1.TypeMeta{
						Kind:       "OAuthClient",
						APIVersion: oauth.GroupVersion.String(),
					},
					ObjectMeta: metav1.ObjectMeta{
						Name:   "test",
						Labels: map[string]string{constants.KubernetesPartOfLabelKey: constants.CheEclipseOrg},
					},
					Secret:       "existing-secret",
					RedirectURIs: []string{"https://che-host/oauth/callback"},
					GrantMethod:  oauth.GrantHandlerPrompt,
				}).
				Build()

			Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

			oauthClient := &oauth.OAuthClient{}
			Expect(test.ExpectFound(types.NamespacedName{Name: "test"}, oauthClient)).To(Succeed())
			Expect(oauthClient.Secret).To(Equal("new-secret"))
		})

		It("should update the secret of the existing OAuthClient with the default name", func() {
			cheCtx = test.NewCheContextBuilder().
				WithCheCluster(&chev2.CheCluster{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "eclipse-che",
						Namespace: "eclipse-che",
					},
					Spec: chev2.CheClusterSpec{
						Networking: chev2.CheClusterSpecNetworking{
							Auth: chev2.Auth{OAuthSecret: "new-secret"},
						},
					},
				}).
				WithObjects(&oauth.OAuthClient{
					TypeMeta: metav1.TypeMeta{
						Kind:       "OAuthClient",
						APIVersion: oauth.GroupVersion.String(),
					},
					ObjectMeta: metav1.ObjectMeta{
						Name:   "eclipse-che-client",
						Labels: map[string]string{constants.KubernetesPartOfLabelKey: constants.CheEclipseOrg},
					},
					Secret:       "existing-secret",
					RedirectURIs: []string{"https://che-host/oauth/callback"},
					GrantMethod:  oauth.GrantHandlerPrompt,
				}).
				Build()

			Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

			oauthClient := &oauth.OAuthClient{}
			Expect(test.ExpectFound(types.NamespacedName{Name: "eclipse-che-client"}, oauthClient)).To(Succeed())
			Expect(oauthClient.Secret).To(Equal("new-secret"))
		})
	})

	Context("Finalize", func() {
		It("should delete the OAuthClient with the default name", func() {
			cheCtx = test.NewCheContextBuilder().
				WithObjects(&oauth.OAuthClient{
					TypeMeta: metav1.TypeMeta{
						Kind:       "OAuthClient",
						APIVersion: oauth.GroupVersion.String(),
					},
					ObjectMeta: metav1.ObjectMeta{
						Name:   "eclipse-che-client",
						Labels: map[string]string{constants.KubernetesPartOfLabelKey: constants.CheEclipseOrg},
					},
					Secret:       "secret",
					RedirectURIs: []string{"https://che-host/oauth/callback"},
					GrantMethod:  oauth.GrantHandlerPrompt,
				}).
				Build()

			Expect(reconciler.Finalize(cheCtx)).To(Succeed())
			Expect(test.ExpectNotFound(types.NamespacedName{Name: "eclipse-che-client"}, &oauth.OAuthClient{})).To(Succeed())
		})

		It("should delete the OAuthClient with a custom name", func() {
			cheCtx = test.NewCheContextBuilder().
				WithCheCluster(&chev2.CheCluster{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "eclipse-che",
						Namespace: "eclipse-che",
					},
					Spec: chev2.CheClusterSpec{
						Networking: chev2.CheClusterSpecNetworking{
							Auth: chev2.Auth{OAuthClientName: "test"},
						},
					},
				}).
				WithObjects(&oauth.OAuthClient{
					TypeMeta: metav1.TypeMeta{
						Kind:       "OAuthClient",
						APIVersion: oauth.GroupVersion.String(),
					},
					ObjectMeta: metav1.ObjectMeta{
						Name:   "test",
						Labels: map[string]string{constants.KubernetesPartOfLabelKey: constants.CheEclipseOrg},
					},
					Secret:       "secret",
					RedirectURIs: []string{"https://che-host/oauth/callback"},
					GrantMethod:  oauth.GrantHandlerPrompt,
				}).
				Build()

			Expect(reconciler.Finalize(cheCtx)).To(Succeed())
			Expect(test.ExpectNotFound(types.NamespacedName{Name: "test"}, &oauth.OAuthClient{})).To(Succeed())
		})
	})
})

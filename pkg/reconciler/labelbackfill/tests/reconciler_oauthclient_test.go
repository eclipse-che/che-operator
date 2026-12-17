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

package tests

import (
	chev2 "github.com/eclipse-che/che-operator/api/v2"
	"github.com/eclipse-che/che-operator/pkg/common/chetypes"
	"github.com/eclipse-che/che-operator/pkg/common/constants"
	"github.com/eclipse-che/che-operator/pkg/common/infrastructure"
	"github.com/eclipse-che/che-operator/pkg/common/test"
	"github.com/eclipse-che/che-operator/pkg/reconciler/labelbackfill"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	oauth "github.com/openshift/api/oauth/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

var _ = Describe("LabelBackfillReconciler OAuthClient", func() {
	var (
		cheCtx     *chetypes.CheContext
		reconciler *labelbackfill.LabelBackfillReconciler
	)

	BeforeEach(func() {
		test.StartOn(infrastructure.OpenShiftV4)
		reconciler = labelbackfill.NewReconciler()
	})

	Context("Reconcile", func() {
		It("should add the part-of label to the OAuthClient with the default name", func() {
			cheCtx = test.NewCheContextBuilder().
				WithObjects(&oauth.OAuthClient{
					TypeMeta: metav1.TypeMeta{
						Kind:       "OAuthClient",
						APIVersion: oauth.GroupVersion.String(),
					},
					ObjectMeta: metav1.ObjectMeta{
						Name: "eclipse-che-client",
					},
				}).
				Build()

			Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

			oauthClient := &oauth.OAuthClient{}
			Expect(test.ExpectFound(types.NamespacedName{Name: "eclipse-che-client"}, oauthClient)).To(Succeed())
			Expect(oauthClient.Labels).To(HaveKeyWithValue(constants.KubernetesPartOfLabelKey, constants.CheEclipseOrg))
		})

		It("should add the part-of label to the OAuthClient with a custom name and keep other labels", func() {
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
						Labels: map[string]string{"foo": "bar"},
					},
				}).
				Build()

			Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

			oauthClient := &oauth.OAuthClient{}
			Expect(test.ExpectFound(types.NamespacedName{Name: "test"}, oauthClient)).To(Succeed())
			Expect(oauthClient.Labels).To(HaveKeyWithValue(constants.KubernetesPartOfLabelKey, constants.CheEclipseOrg))
			Expect(oauthClient.Labels).To(HaveKeyWithValue("foo", "bar"))
		})
	})
})

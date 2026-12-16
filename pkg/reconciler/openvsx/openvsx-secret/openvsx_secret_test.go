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

package openvsxsecret

import (
	chev2 "github.com/eclipse-che/che-operator/api/v2"
	"github.com/eclipse-che/che-operator/pkg/common/chetypes"
	"github.com/eclipse-che/che-operator/pkg/common/infrastructure"
	"github.com/eclipse-che/che-operator/pkg/common/test"
	openvsxcommon "github.com/eclipse-che/che-operator/pkg/reconciler/openvsx/openvsx-common"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/utils/ptr"
)

var _ = Describe("OpenVSXSecretReconciler", func() {
	var (
		cheCtx     *chetypes.CheContext
		reconciler *OpenVSXSecretReconciler
	)

	secretKey := types.NamespacedName{Name: openvsxcommon.DefaultCredentialsSecretName, Namespace: "eclipse-che"}

	newCheCluster := func() *chev2.CheCluster {
		return &chev2.CheCluster{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "eclipse-che",
				Namespace: "eclipse-che",
			},
			Spec: chev2.CheClusterSpec{
				Components: chev2.CheClusterComponents{
					OpenVSXRegistry: chev2.OpenVSXRegistry{
						Enable: new(true),
					},
				},
			},
		}
	}

	BeforeEach(func() {
		test.StartOn(infrastructure.OpenShiftV4)

		reconciler = NewReconciler()
		cheCtx = test.NewCheContextBuilder().WithCheCluster(newCheCluster()).Build()
	})

	It("should create the credentials Secret when the internal registry is enabled", func() {
		Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

		secret := &corev1.Secret{}
		Expect(test.ExpectFound(secretKey, secret)).To(Succeed())
		Expect(secret.Data).To(HaveKey("database-name"))
		Expect(secret.Data).To(HaveKey("database-user"))
		Expect(secret.Data).To(HaveKey("database-password"))
		Expect(secret.Data).To(HaveKey("openvsx-publisher-name"))
		Expect(secret.Data).To(HaveKey("openvsx-publisher-token"))
		Expect(secret.Data).To(HaveKey("openvsx-admin-name"))
		Expect(secret.Data).To(HaveKey("openvsx-admin-token"))
	})

	It("should delete the credentials Secret when the internal registry is disabled", func() {
		Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())
		Expect(test.ExpectFound(secretKey, &corev1.Secret{})).To(Succeed())

		cheCtx.CheCluster.Spec.Components.OpenVSXRegistry.Enable = new(false)
		Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())
		Expect(test.ExpectNotFound(secretKey, &corev1.Secret{})).To(Succeed())
	})

	It("should preserve a user-provided credentials Secret", func() {
		cheCtx.CheCluster.Spec.Components.OpenVSXRegistry.CredentialsSecretName = ptr.To("user-credentials")

		userSecretKey := types.NamespacedName{Name: "user-credentials", Namespace: "eclipse-che"}
		userSecret := &corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "user-credentials",
				Namespace: "eclipse-che",
			},
			Data: map[string][]byte{
				"database-name": []byte("openvsx"),
			},
		}
		Expect(cheCtx.ClusterAPI.Client.Create(cheCtx.Context, userSecret)).To(Succeed())

		Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

		cheCtx.CheCluster.Spec.Components.OpenVSXRegistry.Enable = new(false)
		Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

		// The user-provided Secret is not operator-managed and must survive disabling the registry.
		Expect(test.ExpectFound(userSecretKey, &corev1.Secret{})).To(Succeed())
	})
})

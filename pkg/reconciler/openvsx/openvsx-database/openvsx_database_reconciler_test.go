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

package openvsxdatabase

import (
	chev2 "github.com/eclipse-che/che-operator/api/v2"
	"github.com/eclipse-che/che-operator/pkg/common/chetypes"
	"github.com/eclipse-che/che-operator/pkg/common/infrastructure"
	"github.com/eclipse-che/che-operator/pkg/common/test"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

var _ = Describe("OpenVSXDatabaseReconciler", func() {
	var (
		cheCtx     *chetypes.CheContext
		reconciler *OpenVSXDatabaseReconciler
	)

	resourceKey := types.NamespacedName{Name: ComponentName, Namespace: "eclipse-che"}

	BeforeEach(func() {
		test.StartOn(infrastructure.OpenShiftV4)

		reconciler = NewReconciler()

		cheCtx = test.NewCheContextBuilder().WithCheCluster(
			&chev2.CheCluster{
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
			},
		).Build()
	})

	It("should create all resources", func() {
		Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

		Expect(test.ExpectFound(resourceKey, &appsv1.Deployment{})).To(Succeed())
		Expect(test.ExpectFound(resourceKey, &corev1.Service{})).To(Succeed())
		Expect(test.ExpectFound(resourceKey, &corev1.PersistentVolumeClaim{})).To(Succeed())
	})

	It("should create a PVC with the default claim size", func() {
		Expect(reconciler.syncPVC(cheCtx)).To(Succeed())

		pvc := &corev1.PersistentVolumeClaim{}
		Expect(test.ExpectFound(resourceKey, pvc)).To(Succeed())
		Expect(pvc.Spec.Resources.Requests[corev1.ResourceStorage].Equal(resource.MustParse(pvcClaimSize))).To(BeTrue())
	})

	It("should update the claim size of the existing PVC when it is overridden in the CheCluster", func() {
		Expect(reconciler.syncPVC(cheCtx)).To(Succeed())

		cheCtx.CheCluster.Spec.Components.OpenVSXRegistry.Database = &chev2.OpenVSXDatabase{
			Storage: &chev2.PVC{
				ClaimSize: "4Gi",
			},
		}

		Expect(reconciler.syncPVC(cheCtx)).To(Succeed())

		pvc := &corev1.PersistentVolumeClaim{}
		Expect(test.ExpectFound(resourceKey, pvc)).To(Succeed())
		Expect(pvc.Spec.Resources.Requests[corev1.ResourceStorage].Equal(resource.MustParse("4Gi"))).To(BeTrue())
		Expect(pvcClaimSize).ToNot(Equal("4Gi"))
	})

	When("the internal OpenVSX registry is disabled", func() {
		BeforeEach(func() {
			Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

			cheCtx.CheCluster.Spec.Components.OpenVSXRegistry.Enable = new(false)
		})

		It("should delete all resources", func() {
			Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

			Expect(test.ExpectNotFound(resourceKey, &appsv1.Deployment{})).To(Succeed())
			Expect(test.ExpectNotFound(resourceKey, &corev1.Service{})).To(Succeed())
			Expect(test.ExpectNotFound(resourceKey, &corev1.PersistentVolumeClaim{})).To(Succeed())
		})
	})
})

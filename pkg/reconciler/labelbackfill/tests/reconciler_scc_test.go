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
	containercapabilities "github.com/eclipse-che/che-operator/pkg/reconciler/container-capabilities"
	"github.com/eclipse-che/che-operator/pkg/reconciler/labelbackfill"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	securityv1 "github.com/openshift/api/security/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

var _ = Describe("LabelBackfillReconciler Container Capabilities SCC", func() {
	var (
		cheCtx     *chetypes.CheContext
		reconciler *labelbackfill.LabelBackfillReconciler
	)

	BeforeEach(func() {
		reconciler = labelbackfill.NewReconciler()
	})

	Context("Reconcile", func() {
		Context("when the default container run and build SCCs exist without the part-of label", func() {
			BeforeEach(func() {
				test.StartOn(infrastructure.OpenShiftV4)

				cheCtx = test.NewCheContextBuilder().
					WithObjects(
						scc(containercapabilities.DefaultContainerRunSccName),
						scc(containercapabilities.DefaultContainerBuildSccName),
					).
					Build()
			})

			It("should add the part-of label to both SCCs", func() {
				Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

				validateSCCPartOfLabel(containercapabilities.DefaultContainerRunSccName)
				validateSCCPartOfLabel(containercapabilities.DefaultContainerBuildSccName)
			})
		})

		Context("when custom SCCs are configured in the CheCluster spec", func() {
			BeforeEach(func() {
				test.StartOn(infrastructure.OpenShiftV4)

				cheCluster := &chev2.CheCluster{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "eclipse-che",
						Namespace: "eclipse-che",
					},
					Spec: chev2.CheClusterSpec{
						DevEnvironments: chev2.CheClusterDevEnvironments{
							ContainerRunConfiguration: &chev2.ContainerRunConfiguration{
								OpenShiftSecurityContextConstraint: "custom-run-scc",
							},
							ContainerBuildConfiguration: &chev2.ContainerBuildConfiguration{
								OpenShiftSecurityContextConstraint: "custom-build-scc",
							},
						},
					},
				}

				cheCtx = test.NewCheContextBuilder().
					WithCheCluster(cheCluster).
					WithObjects(
						scc("custom-run-scc"),
						scc("custom-build-scc"),
					).
					Build()
			})

			It("should not add the part-of label to the custom SCCs", func() {
				Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

				validateSCCHasNoPartOfLabel("custom-run-scc")
				validateSCCHasNoPartOfLabel("custom-build-scc")
			})
		})

		Context("when the SCCs do not exist", func() {
			BeforeEach(func() {
				test.StartOn(infrastructure.OpenShiftV4)

				cheCtx = test.NewCheContextBuilder().Build()
			})

			It("should not fail and not create anything", func() {
				Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

				Expect(test.ExpectNotFound(
					types.NamespacedName{Name: containercapabilities.DefaultContainerRunSccName},
					&securityv1.SecurityContextConstraints{},
				)).To(Succeed())
				Expect(test.ExpectNotFound(
					types.NamespacedName{Name: containercapabilities.DefaultContainerBuildSccName},
					&securityv1.SecurityContextConstraints{},
				)).To(Succeed())
			})
		})
	})
})

func scc(name string) *securityv1.SecurityContextConstraints {
	return &securityv1.SecurityContextConstraints{
		TypeMeta: metav1.TypeMeta{
			Kind:       "SecurityContextConstraints",
			APIVersion: securityv1.GroupVersion.String(),
		},
		ObjectMeta: metav1.ObjectMeta{
			Name: name,
		},
	}
}

func validateSCCPartOfLabel(name string) {
	updated := &securityv1.SecurityContextConstraints{}
	key := types.NamespacedName{Name: name}
	Expect(test.ExpectFound(key, updated)).To(Succeed())
	Expect(updated.GetLabels()[constants.KubernetesPartOfLabelKey]).To(Equal(constants.CheEclipseOrg))
}

func validateSCCHasNoPartOfLabel(name string) {
	updated := &securityv1.SecurityContextConstraints{}
	key := types.NamespacedName{Name: name}
	Expect(test.ExpectFound(key, updated)).To(Succeed())
	Expect(updated.GetLabels()).ToNot(HaveKey(constants.KubernetesPartOfLabelKey))
}

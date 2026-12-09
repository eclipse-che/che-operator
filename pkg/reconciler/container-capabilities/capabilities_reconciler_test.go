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

package containercapabilities

import (
	chev2 "github.com/eclipse-che/che-operator/api/v2"
	"github.com/eclipse-che/che-operator/pkg/common/chelabels"
	"github.com/eclipse-che/che-operator/pkg/common/chetypes"
	"github.com/eclipse-che/che-operator/pkg/common/constants"
	"github.com/eclipse-che/che-operator/pkg/common/infrastructure"
	defaults "github.com/eclipse-che/che-operator/pkg/common/operator-defaults"
	"github.com/eclipse-che/che-operator/pkg/common/test"
	"github.com/eclipse-che/che-operator/pkg/deploy"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	securityv1 "github.com/openshift/api/security/v1"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

var _ = Describe("Container Capabilities Reconciler", func() {
	var (
		cheCtx     *chetypes.CheContext
		reconciler *CapabilitiesReconciler
	)

	BeforeEach(func() {
		test.StartOn(infrastructure.OpenShiftV4)

		reconciler = NewReconciler()
	})

	Context("Reconcile", func() {
		BeforeEach(func() {
			cheCtx = test.NewCheContextBuilder().WithObjects(newDevWorkspaceControllerPod()).Build()
		})

		When("the capabilities are enabled", func() {
			BeforeEach(func() {
				Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

				cheCtx.CheCluster.Spec.DevEnvironments.DisableContainerBuildCapabilities = new(false)
				cheCtx.CheCluster.Spec.DevEnvironments.ContainerBuildConfiguration = &chev2.ContainerBuildConfiguration{
					OpenShiftSecurityContextConstraint: "scc-build",
				}
				cheCtx.CheCluster.Spec.DevEnvironments.DisableContainerRunCapabilities = new(false)
				cheCtx.CheCluster.Spec.DevEnvironments.ContainerRunConfiguration = &chev2.ContainerRunConfiguration{
					OpenShiftSecurityContextConstraint: "scc-run",
				}

				Expect(cheCtx.ClusterAPI.Client.Update(cheCtx.Context, cheCtx.CheCluster)).To(Succeed())
			})

			It("should create the Build and Run capability objects", func() {
				Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

				Expect(test.ExpectFound(types.NamespacedName{Name: "scc-build"}, &securityv1.SecurityContextConstraints{})).To(Succeed())
				Expect(test.ExpectFound(types.NamespacedName{Name: reconciler.buildCapability.getDWOClusterRoleName()}, &rbacv1.ClusterRole{})).To(Succeed())

				crb := &rbacv1.ClusterRoleBinding{}
				Expect(test.ExpectFound(types.NamespacedName{Name: reconciler.buildCapability.getDWOClusterRoleBindingName()}, crb)).To(Succeed())
				Expect(crb.Subjects[0].Namespace).To(Equal("devworkspace-controller"))

				Expect(test.ExpectFound(types.NamespacedName{Name: reconciler.buildCapability.GetUserRoleName()}, &rbacv1.ClusterRole{})).To(Succeed())
			})

			It("should create the Run capability objects", func() {
				Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

				Expect(test.ExpectFound(types.NamespacedName{Name: "scc-run"}, &securityv1.SecurityContextConstraints{})).To(Succeed())
				Expect(test.ExpectFound(types.NamespacedName{Name: reconciler.runCapability.getDWOClusterRoleName()}, &rbacv1.ClusterRole{})).To(Succeed())

				crb := &rbacv1.ClusterRoleBinding{}
				Expect(test.ExpectFound(types.NamespacedName{Name: reconciler.runCapability.getDWOClusterRoleBindingName()}, crb)).To(Succeed())
				Expect(crb.Subjects[0].Namespace).To(Equal("devworkspace-controller"))

				Expect(test.ExpectFound(types.NamespacedName{Name: reconciler.runCapability.GetUserRoleName()}, &rbacv1.ClusterRole{})).To(Succeed())
			})

			It("should delete the capability objects once disabled", func() {
				Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

				disableCapabilities(cheCtx)
				Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

				Expect(test.ExpectNotFound(types.NamespacedName{Name: "scc-build"}, &securityv1.SecurityContextConstraints{})).To(Succeed())
				Expect(test.ExpectNotFound(types.NamespacedName{Name: reconciler.buildCapability.getDWOClusterRoleName()}, &rbacv1.ClusterRole{})).To(Succeed())
				Expect(test.ExpectNotFound(types.NamespacedName{Name: reconciler.buildCapability.getDWOClusterRoleBindingName()}, &rbacv1.ClusterRoleBinding{})).To(Succeed())
				Expect(test.ExpectNotFound(types.NamespacedName{Name: reconciler.buildCapability.GetUserRoleName()}, &rbacv1.ClusterRole{})).To(Succeed())

				Expect(test.ExpectNotFound(types.NamespacedName{Name: "scc-run"}, &securityv1.SecurityContextConstraints{})).To(Succeed())
				Expect(test.ExpectNotFound(types.NamespacedName{Name: reconciler.runCapability.getDWOClusterRoleName()}, &rbacv1.ClusterRole{})).To(Succeed())
				Expect(test.ExpectNotFound(types.NamespacedName{Name: reconciler.runCapability.getDWOClusterRoleBindingName()}, &rbacv1.ClusterRoleBinding{})).To(Succeed())
				Expect(test.ExpectNotFound(types.NamespacedName{Name: reconciler.runCapability.GetUserRoleName()}, &rbacv1.ClusterRole{})).To(Succeed())
			})
		})
	})

	Context("managed SCC", func() {
		When("an operator-managed SCC exists with outdated capabilities", func() {
			BeforeEach(func() {
				sccRun := &securityv1.SecurityContextConstraints{
					TypeMeta: metav1.TypeMeta{
						Kind:       "SecurityContextConstraints",
						APIVersion: securityv1.GroupVersion.String(),
					},
					ObjectMeta: metav1.ObjectMeta{
						Name:   "scc-run",
						Labels: chelabels.GetOperatorManagedLabels(defaults.GetCheFlavor()),
					},
					AllowedCapabilities: []corev1.Capability{"SETUID", "SETGID"},
				}

				cheCtx = test.NewCheContextBuilder().WithObjects(newDevWorkspaceControllerPod(), sccRun).Build()

				cheCtx.CheCluster.Spec.DevEnvironments.DisableContainerBuildCapabilities = new(true)

				cheCtx.CheCluster.Spec.DevEnvironments.DisableContainerRunCapabilities = new(false)
				cheCtx.CheCluster.Spec.DevEnvironments.ContainerRunConfiguration = &chev2.ContainerRunConfiguration{
					OpenShiftSecurityContextConstraint: "scc-run",
				}

				Expect(cheCtx.ClusterAPI.Client.Update(cheCtx.Context, cheCtx.CheCluster)).To(Succeed())
			})

			It("should update the SCC with the new capabilities", func() {
				Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

				scc := &securityv1.SecurityContextConstraints{}
				Expect(test.ExpectFound(types.NamespacedName{Name: "scc-run"}, scc)).To(Succeed())
				Expect(scc.AllowedCapabilities).To(Equal([]corev1.Capability{"SETUID", "SETGID", "CHOWN"}))
				Expect(scc.UserNamespaceLevel).To(Equal(securityv1.NamespaceLevelRequirePod))
			})
		})

		When("an unmanaged SCC already exists", func() {
			BeforeEach(func() {
				cheCtx = test.NewCheContextBuilder().
					WithObjects(
						newDevWorkspaceControllerPod(),
						newUnmanagedSCC("scc-build"),
						newUnmanagedSCC("scc-run"),
					).
					Build()
				cheCtx.DWONamespace = "devworkspace-controller"

				cheCtx.CheCluster.Spec.DevEnvironments.DisableContainerBuildCapabilities = new(false)
				cheCtx.CheCluster.Spec.DevEnvironments.ContainerBuildConfiguration = &chev2.ContainerBuildConfiguration{
					OpenShiftSecurityContextConstraint: "scc-build",
				}
				cheCtx.CheCluster.Spec.DevEnvironments.DisableContainerRunCapabilities = new(false)
				cheCtx.CheCluster.Spec.DevEnvironments.ContainerRunConfiguration = &chev2.ContainerRunConfiguration{
					OpenShiftSecurityContextConstraint: "scc-run",
				}

				Expect(cheCtx.ClusterAPI.Client.Update(cheCtx.Context, cheCtx.CheCluster)).To(Succeed())
			})

			It("should not take over the SCC", func() {
				Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

				sccBuild := &securityv1.SecurityContextConstraints{}
				Expect(test.ExpectFound(types.NamespacedName{Name: "scc-build"}, sccBuild)).To(Succeed())
				Expect(sccBuild.Labels[deploy.GetManagedByLabel()]).To(BeEmpty())

				sccRun := &securityv1.SecurityContextConstraints{}
				Expect(test.ExpectFound(types.NamespacedName{Name: "scc-run"}, sccRun)).To(Succeed())
				Expect(sccRun.Labels[deploy.GetManagedByLabel()]).To(BeEmpty())
			})

			It("should not delete the unmanaged SCC once disabled", func() {
				Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

				disableCapabilities(cheCtx)
				Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

				Expect(test.ExpectFound(types.NamespacedName{Name: "scc-build"}, &securityv1.SecurityContextConstraints{})).To(Succeed())
				Expect(test.ExpectFound(types.NamespacedName{Name: "scc-run"}, &securityv1.SecurityContextConstraints{})).To(Succeed())
			})
		})
	})
})

func newDevWorkspaceControllerPod() *corev1.Pod {
	return &corev1.Pod{
		TypeMeta: metav1.TypeMeta{
			Kind:       "Pod",
			APIVersion: "v1",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:      "devworkspace-controller",
			Namespace: "devworkspace-controller",
			Labels: map[string]string{
				constants.KubernetesNameLabelKey:   constants.DevWorkspaceControllerName,
				constants.KubernetesPartOfLabelKey: constants.DevWorkspaceOperatorName,
			},
		},
		Spec: corev1.PodSpec{
			ServiceAccountName: constants.DevWorkspaceServiceAccountName,
		},
	}
}

func newUnmanagedSCC(name string) *securityv1.SecurityContextConstraints {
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

func disableCapabilities(cheCtx *chetypes.CheContext) {
	cheCtx.CheCluster.Spec.DevEnvironments.DisableContainerBuildCapabilities = new(true)
	cheCtx.CheCluster.Spec.DevEnvironments.DisableContainerRunCapabilities = new(true)

	Expect(cheCtx.ClusterAPI.Client.Update(cheCtx.Context, cheCtx.CheCluster)).To(Succeed())
}

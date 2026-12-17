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

package specmigration

import (
	"encoding/json"

	chev2 "github.com/eclipse-che/che-operator/api/v2"
	"github.com/eclipse-che/che-operator/pkg/common/chetypes"
	"github.com/eclipse-che/che-operator/pkg/common/infrastructure"
	"github.com/eclipse-che/che-operator/pkg/common/test"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"
)

var _ = Describe("SpecMigrationReconciler", func() {
	var cheCtx *chetypes.CheContext

	BeforeEach(func() {
		test.StartOn(infrastructure.Kubernetes)
	})

	It("should append CHOWN to a user-configured capabilities list and mark the task done", func() {
		// CheURL and CheVersion are set, so Che is being upgraded, not installed
		cheCluster := &chev2.CheCluster{
			ObjectMeta: metav1.ObjectMeta{
				Namespace: "eclipse-che",
				Name:      "eclipse-che",
			},
			Status: chev2.CheClusterStatus{
				CheURL:     "https://che-host",
				CheVersion: "7.50.0",
			},
			Spec: chev2.CheClusterSpec{
				DevEnvironments: chev2.CheClusterDevEnvironments{
					ContainerRunConfiguration: &chev2.ContainerRunConfiguration{
						ContainerSecurityContext: &corev1.SecurityContext{
							Capabilities: &corev1.Capabilities{
								Add: []corev1.Capability{"NET_BIND_SERVICE"},
							},
						},
					},
				},
			},
		}
		cheCtx = test.NewCheContextBuilder().WithCheCluster(cheCluster).Build()

		reconciler := NewReconciler()
		Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

		// the task is recorded as done in the annotation
		fields := map[string]string{}
		Expect(json.Unmarshal([]byte(cheCtx.CheCluster.GetAnnotations()[cheClusterSpecMigrationAnnotation]), &fields)).To(Succeed())
		Expect(fields["spec.devEnvironments.containerRunConfiguration.containerSecurityContext.capabilities.add"]).To(Equal("true"))

		// CHOWN is appended once, not duplicated by the second reconcile
		capabilities := cheCtx.CheCluster.Spec.DevEnvironments.ContainerRunConfiguration.ContainerSecurityContext.Capabilities.Add
		Expect(capabilities).To(Equal([]corev1.Capability{"NET_BIND_SERVICE", "CHOWN"}))
	})

	It("should skip migration funcs but mark tasks done on installation", func() {
		// CheVersion is not set, so Che is being installed, not upgraded;
		// the webhook defaulting already includes CHOWN on fresh installs
		cheCluster := &chev2.CheCluster{
			ObjectMeta: metav1.ObjectMeta{
				Namespace: "eclipse-che",
				Name:      "eclipse-che",
			},
			Spec: chev2.CheClusterSpec{
				DevEnvironments: chev2.CheClusterDevEnvironments{
					ContainerRunConfiguration: &chev2.ContainerRunConfiguration{
						ContainerSecurityContext: &corev1.SecurityContext{
							Capabilities: &corev1.Capabilities{
								Add: []corev1.Capability{"NET_BIND_SERVICE"},
							},
						},
					},
				},
			},
		}
		cheCtx = test.NewCheContextBuilder().WithCheCluster(cheCluster).Build()

		reconciler := NewReconciler()
		Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

		// the migration func is not executed on installation
		capabilities := cheCtx.CheCluster.Spec.DevEnvironments.ContainerRunConfiguration.ContainerSecurityContext.Capabilities.Add
		Expect(capabilities).To(Equal([]corev1.Capability{"NET_BIND_SERVICE"}))

		// but the task is still recorded as done, so it won't run on the next reconcile
		fields := map[string]string{}
		Expect(json.Unmarshal([]byte(cheCtx.CheCluster.GetAnnotations()[cheClusterSpecMigrationAnnotation]), &fields)).To(Succeed())
		Expect(fields["spec.devEnvironments.containerRunConfiguration.containerSecurityContext.capabilities.add"]).To(Equal("true"))
	})

	Describe("spec.components.openVSXRegistry.enable", func() {
		const field = "spec.components.openVSXRegistry.enable"

		// Returns a CheCluster that is being upgraded, with the given stored enable value.
		upgradedCheCluster := func(enable *bool) *chev2.CheCluster {
			return &chev2.CheCluster{
				ObjectMeta: metav1.ObjectMeta{
					Namespace: "eclipse-che",
					Name:      "eclipse-che",
				},
				Status: chev2.CheClusterStatus{
					CheURL:     "https://che-host",
					CheVersion: "7.50.0",
				},
				Spec: chev2.CheClusterSpec{
					Components: chev2.CheClusterComponents{
						OpenVSXRegistry: chev2.OpenVSXRegistry{
							Enable: enable,
						},
					},
				},
			}
		}

		completedFields := func() map[string]string {
			fields := map[string]string{}
			annotation := cheCtx.CheCluster.GetAnnotations()[cheClusterSpecMigrationAnnotation]
			Expect(json.Unmarshal([]byte(annotation), &fields)).To(Succeed())
			return fields
		}

		It("should clear a stored false on upgrade so the operator default applies", func() {
			cheCtx = test.NewCheContextBuilder().WithCheCluster(upgradedCheCluster(ptr.To(false))).Build()

			reconciler := NewReconciler()
			Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

			Expect(cheCtx.CheCluster.Spec.Components.OpenVSXRegistry.Enable).To(BeNil())
			Expect(completedFields()[field]).To(Equal("true"))
		})

		It("should keep a stored true on upgrade", func() {
			cheCtx = test.NewCheContextBuilder().WithCheCluster(upgradedCheCluster(ptr.To(true))).Build()

			reconciler := NewReconciler()
			Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

			Expect(cheCtx.CheCluster.Spec.Components.OpenVSXRegistry.Enable).To(Equal(ptr.To(true)))
			Expect(completedFields()[field]).To(Equal("true"))
		})

		It("should not run on installation but still mark the task done", func() {
			// CheVersion is not set, so Che is being installed: a value present here was
			// chosen by whoever created the CheCluster and must not be touched.
			cheCluster := upgradedCheCluster(ptr.To(false))
			cheCluster.Status = chev2.CheClusterStatus{}
			cheCtx = test.NewCheContextBuilder().WithCheCluster(cheCluster).Build()

			reconciler := NewReconciler()
			Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

			Expect(cheCtx.CheCluster.Spec.Components.OpenVSXRegistry.Enable).To(Equal(ptr.To(false)))
			Expect(completedFields()[field]).To(Equal("true"))
		})

		It("should keep a false set after the migration already ran", func() {
			cheCluster := upgradedCheCluster(ptr.To(false))
			cheCluster.Annotations = map[string]string{
				cheClusterSpecMigrationAnnotation: `{"` + field + `":"true"}`,
			}
			cheCtx = test.NewCheContextBuilder().WithCheCluster(cheCluster).Build()

			reconciler := NewReconciler()
			Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

			Expect(cheCtx.CheCluster.Spec.Components.OpenVSXRegistry.Enable).To(Equal(ptr.To(false)))
		})
	})

	It("should treat a corrupted annotation as empty and rewrite it", func() {
		// CheURL and CheVersion are set, so Che is being upgraded, not installed
		cheCluster := &chev2.CheCluster{
			ObjectMeta: metav1.ObjectMeta{
				Namespace:   "eclipse-che",
				Name:        "eclipse-che",
				Annotations: map[string]string{cheClusterSpecMigrationAnnotation: "{corrupted"},
			},
			Status: chev2.CheClusterStatus{
				CheURL:     "https://che-host",
				CheVersion: "7.50.0",
			},
			Spec: chev2.CheClusterSpec{
				DevEnvironments: chev2.CheClusterDevEnvironments{
					ContainerRunConfiguration: &chev2.ContainerRunConfiguration{
						ContainerSecurityContext: &corev1.SecurityContext{
							Capabilities: &corev1.Capabilities{
								Add: []corev1.Capability{"NET_BIND_SERVICE"},
							},
						},
					},
				},
			},
		}
		cheCtx = test.NewCheContextBuilder().WithCheCluster(cheCluster).Build()

		reconciler := NewReconciler()
		Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

		// the tasks are re-evaluated
		capabilities := cheCtx.CheCluster.Spec.DevEnvironments.ContainerRunConfiguration.ContainerSecurityContext.Capabilities.Add
		Expect(capabilities).To(Equal([]corev1.Capability{"NET_BIND_SERVICE", "CHOWN"}))

		// the annotation is rewritten with valid data
		fields := map[string]string{}
		Expect(json.Unmarshal([]byte(cheCtx.CheCluster.GetAnnotations()[cheClusterSpecMigrationAnnotation]), &fields)).To(Succeed())
		Expect(fields["spec.devEnvironments.containerRunConfiguration.containerSecurityContext.capabilities.add"]).To(Equal("true"))
	})
})

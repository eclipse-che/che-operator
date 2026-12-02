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

package resources

import (
	chev2 "github.com/eclipse-che/che-operator/api/v2"
	"github.com/eclipse-che/che-operator/pkg/common/infrastructure"
	"github.com/eclipse-che/che-operator/pkg/common/test"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

var _ = Describe("Container", func() {
	var containers []corev1.Container

	BeforeEach(func() {
		containers = []corev1.Container{{Name: "test"}}
	})

	Describe("applyOverrides", func() {
		It("should do nothing when overrides are nil", func() {
			containers[0].Image = "test/test:next"
			Container.applyOverrides(containers, nil)
			Expect(containers[0].Image).To(Equal("test/test:next"))
		})

		Context("Image", func() {
			It("should override image", func() {
				Container.applyOverrides(containers, []chev2.Container{{Image: "custom/image:1.0.0"}})
				Expect(containers[0].Image).To(Equal("custom/image:1.0.0"))
			})

			It("should keep image when not overridden", func() {
				containers[0].Image = "test/test:next"
				Container.applyOverrides(containers, []chev2.Container{{Env: []corev1.EnvVar{{Name: "test", Value: "test"}}}})
				Expect(containers[0].Image).To(Equal("test/test:next"))
			})
		})

		Context("ImagePullPolicy", func() {
			It("should use ImagePullPolicy set explicitly", func() {
				containers[0].Image = "test/test:test"
				containers[0].ImagePullPolicy = corev1.PullIfNotPresent

				Container.applyOverrides(containers, []chev2.Container{{ImagePullPolicy: corev1.PullNever}})
				Expect(containers[0].ImagePullPolicy).To(Equal(corev1.PullNever))
			})

			It("should set ImagePullPolicy from image if not set", func() {
				containers[0].Image = "test/test:next"

				Container.applyOverrides(containers, []chev2.Container{{}})
				Expect(containers[0].ImagePullPolicy).To(Equal(corev1.PullAlways))
			})

			It("should update ImagePullPolicy if image is overridden", func() {
				containers[0].Image = "test/test:next"
				containers[0].ImagePullPolicy = corev1.PullAlways

				Container.applyOverrides(containers, []chev2.Container{{Image: "test/test:1.0.0"}})
				Expect(containers[0].ImagePullPolicy).To(Equal(corev1.PullIfNotPresent))
			})

			It("should update ImagePullPolicy to Always for next tag", func() {
				containers[0].Image = "test/test:test"

				Container.applyOverrides(containers, []chev2.Container{{Image: "test/test:next"}})
				Expect(containers[0].ImagePullPolicy).To(Equal(corev1.PullAlways))
			})

			It("should keep ImagePullPolicy if neither image nor ImagePullPolicy is overridden", func() {
				containers[0].Image = "test/test:next"
				containers[0].ImagePullPolicy = corev1.PullIfNotPresent

				Container.applyOverrides(containers, []chev2.Container{{Env: []corev1.EnvVar{{Name: "test", Value: "test"}}}})
				Expect(containers[0].ImagePullPolicy).To(Equal(corev1.PullIfNotPresent))
			})
		})

		Context("Env", func() {
			It("should merge env variables by name", func() {
				containers[0].Env = []corev1.EnvVar{
					{Name: "env_1", Value: "value_1"},
					{Name: "env_3", Value: "value_3"},
				}

				Container.applyOverrides(containers, []chev2.Container{{
					Env: []corev1.EnvVar{
						{Name: "env_1", Value: "value_2"},
						{Name: "env_2", Value: "value_2"},
					},
				}})

				Expect(containers[0].Env).To(Equal([]corev1.EnvVar{
					{Name: "env_1", Value: "value_2"},
					{Name: "env_3", Value: "value_3"},
					{Name: "env_2", Value: "value_2"},
				}))
			})
		})

		Context("VolumeMounts", func() {
			It("should merge volume mounts by name", func() {
				containers[0].VolumeMounts = []corev1.VolumeMount{
					{Name: "vm-1", MountPath: "/a"},
					{Name: "vm-3", MountPath: "/c"},
				}

				Container.applyOverrides(containers, []chev2.Container{{
					VolumeMounts: []corev1.VolumeMount{
						{Name: "vm-1", MountPath: "/b"},
						{Name: "vm-2", MountPath: "/d"},
					},
				}})

				Expect(containers[0].VolumeMounts).To(Equal([]corev1.VolumeMount{
					{Name: "vm-1", MountPath: "/b"},
					{Name: "vm-3", MountPath: "/c"},
					{Name: "vm-2", MountPath: "/d"},
				}))
			})
		})

		Context("Resources", func() {
			It("should set requests and limits when not set", func() {
				Container.applyOverrides(containers, []chev2.Container{{
					Resources: &chev2.ResourceRequirements{
						Requests: &chev2.ResourceList{
							Memory: new(resource.MustParse("100Mi")),
						},
						Limits: &chev2.ResourceList{
							Memory: new(resource.MustParse("200Mi")),
						},
					},
				}})

				Expect(containers[0].Resources.Requests.Memory().String()).To(Equal("100Mi"))
				Expect(containers[0].Resources.Limits.Memory().String()).To(Equal("200Mi"))
			})

			It("should override CPU and memory values", func() {
				containers[0].Resources = corev1.ResourceRequirements{
					Requests: corev1.ResourceList{
						corev1.ResourceMemory: resource.MustParse("100Mi"),
						corev1.ResourceCPU:    resource.MustParse("1"),
					},
					Limits: corev1.ResourceList{
						corev1.ResourceMemory: resource.MustParse("200Mi"),
						corev1.ResourceCPU:    resource.MustParse("2"),
					},
				}

				Container.applyOverrides(containers, []chev2.Container{{
					Resources: &chev2.ResourceRequirements{
						Limits: &chev2.ResourceList{
							Cpu: new(resource.MustParse("500m")),
						},
					},
				}})

				Expect(containers[0].Resources.Requests.Cpu().String()).To(Equal("1"))
				Expect(containers[0].Resources.Requests.Memory().String()).To(Equal("100Mi"))
				Expect(containers[0].Resources.Limits.Cpu().String()).To(Equal("500m"))
				Expect(containers[0].Resources.Limits.Memory().String()).To(Equal("200Mi"))
			})

			It("should remove entry when override value is zero", func() {
				containers[0].Resources = corev1.ResourceRequirements{
					Limits: corev1.ResourceList{
						corev1.ResourceMemory: resource.MustParse("200Mi"),
						corev1.ResourceCPU:    resource.MustParse("2"),
					},
				}

				Container.applyOverrides(containers, []chev2.Container{{
					Resources: &chev2.ResourceRequirements{
						Limits: &chev2.ResourceList{
							Memory: new(resource.MustParse("0")),
						},
					},
				}})

				Expect(containers[0].Resources.Limits).To(HaveKey(corev1.ResourceCPU))
				Expect(containers[0].Resources.Limits).ToNot(HaveKey(corev1.ResourceMemory))
			})

			It("should remove CPU entry when override value is zero", func() {
				containers[0].Resources = corev1.ResourceRequirements{
					Requests: corev1.ResourceList{
						corev1.ResourceCPU: resource.MustParse("1"),
					},
				}

				Container.applyOverrides(containers, []chev2.Container{{
					Resources: &chev2.ResourceRequirements{
						Requests: &chev2.ResourceList{
							Cpu: new(resource.MustParse("0")),
						},
					},
				}})

				Expect(containers[0].Resources.Requests).To(BeNil())
			})
		})

		Context("SecurityContext", func() {
			It("should merge security context fields", func() {
				runAs := int64(1001)
				containers[0].SecurityContext = &corev1.SecurityContext{
					AllowPrivilegeEscalation: new(false),
				}

				Container.applyOverrides(containers, []chev2.Container{{
					SecurityContext: &corev1.SecurityContext{
						RunAsUser: &runAs,
					},
				}})

				Expect(containers[0].SecurityContext.RunAsUser).To(Equal(new(runAs)))
				Expect(containers[0].SecurityContext.AllowPrivilegeEscalation).To(Equal(new(false)))
			})

			It("should create security context when not set", func() {
				Expect(containers[0].SecurityContext).To(BeNil())

				Container.applyOverrides(containers, []chev2.Container{{
					SecurityContext: &corev1.SecurityContext{
						RunAsNonRoot: new(true),
					},
				}})

				Expect(containers[0].SecurityContext).ToNot(BeNil())
				Expect(containers[0].SecurityContext.RunAsNonRoot).To(Equal(new(true)))
			})

			It("should override all security context fields", func() {
				overrides := &corev1.SecurityContext{
					Capabilities: &corev1.Capabilities{
						Add: []corev1.Capability{"NET_ADMIN"},
					},
					Privileged:               new(true),
					SELinuxOptions:           &corev1.SELinuxOptions{User: "system_u"},
					WindowsOptions:           &corev1.WindowsSecurityContextOptions{GMSACredentialSpecName: new("gmsa")},
					RunAsUser:                new(int64(1001)),
					RunAsGroup:               new(int64(1001)),
					RunAsNonRoot:             new(true),
					ReadOnlyRootFilesystem:   new(true),
					AllowPrivilegeEscalation: new(false),
					ProcMount:                new(corev1.DefaultProcMount),
					SeccompProfile:           &corev1.SeccompProfile{Type: corev1.SeccompProfileTypeRuntimeDefault},
					AppArmorProfile:          &corev1.AppArmorProfile{Type: corev1.AppArmorProfileTypeRuntimeDefault},
				}

				Container.applyOverrides(containers, []chev2.Container{{SecurityContext: overrides}})

				Expect(containers[0].SecurityContext).To(Equal(overrides))
			})
		})
	})

	Describe("trimCPULimit", func() {
		It("should remove CPU limit when no LimitRange exists", func() {
			test.StartOn(infrastructure.Kubernetes)

			cheCtx := test.NewCheContextBuilder().Build()
			containers[0].Resources = corev1.ResourceRequirements{
				Limits: corev1.ResourceList{
					corev1.ResourceCPU:    resource.MustParse("250m"),
					corev1.ResourceMemory: resource.MustParse("128Mi"),
				},
			}

			Expect(Container.trimCPULimit(cheCtx, cheCtx.CheCluster.Namespace, containers, nil)).To(Succeed())
			Expect(containers[0].Resources.Limits).ToNot(HaveKey(corev1.ResourceCPU))
			Expect(containers[0].Resources.Limits).To(HaveKey(corev1.ResourceMemory))
		})

		It("should keep CPU limit when LimitRange exists", func() {
			test.StartOn(infrastructure.Kubernetes)

			cheCtxWithLimitRange := test.NewCheContextBuilder().WithObjects(
				&corev1.LimitRange{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "test",
						Namespace: "eclipse-che",
					},
				},
			).Build()

			containers[0].Resources = corev1.ResourceRequirements{
				Limits: corev1.ResourceList{
					corev1.ResourceCPU: resource.MustParse("250m"),
				},
			}

			Expect(Container.trimCPULimit(cheCtxWithLimitRange, cheCtxWithLimitRange.CheCluster.Namespace, containers, nil)).To(Succeed())
			Expect(containers[0].Resources.Limits.Cpu().String()).To(Equal("250m"))
		})
	})

	Describe("Customize", func() {
		BeforeEach(func() {
			test.StartOn(infrastructure.Kubernetes)

			containers[0].Resources = corev1.ResourceRequirements{
				Limits: corev1.ResourceList{
					corev1.ResourceCPU:    resource.MustParse("250m"),
					corev1.ResourceMemory: resource.MustParse("128Mi"),
				},
			}
		})

		It("should trim CPU limit when no LimitRange exists and no overrides are set", func() {
			cheCtx := test.NewCheContextBuilder().Build()

			Expect(Container.Customize(cheCtx, cheCtx.CheCluster.Namespace, containers, nil)).To(Succeed())

			Expect(containers[0].Resources.Limits).ToNot(HaveKey(corev1.ResourceCPU))
			Expect(containers[0].Resources.Limits.Memory().String()).To(Equal("128Mi"))
		})

		It("should keep CPU limit when LimitRange exists and apply overrides", func() {
			cheCtx := test.NewCheContextBuilder().WithObjects(
				&corev1.LimitRange{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "test",
						Namespace: "eclipse-che",
					},
				},
			).Build()

			Expect(Container.Customize(
				cheCtx,
				cheCtx.CheCluster.Namespace,
				containers,
				[]chev2.Container{{Image: "custom/image:1.0.0"}},
			)).To(Succeed())

			Expect(containers[0].Resources.Limits.Cpu().String()).To(Equal("250m"))
			Expect(containers[0].Image).To(Equal("custom/image:1.0.0"))
		})

		It("should set overridden CPU limit when no LimitRange exists", func() {
			cheCtx := test.NewCheContextBuilder().Build()

			Expect(Container.Customize(
				cheCtx,
				cheCtx.CheCluster.Namespace,
				containers,
				[]chev2.Container{{
					Name: "test",
					Resources: &chev2.ResourceRequirements{
						Limits: &chev2.ResourceList{
							Cpu: new(resource.MustParse("500m")),
						},
					},
				}},
			)).To(Succeed())

			Expect(containers[0].Resources.Limits.Cpu().String()).To(Equal("500m"))
			Expect(containers[0].Resources.Limits.Memory().String()).To(Equal("128Mi"))
		})

		It("should not panic on empty, non-nil overrides", func() {
			cheCtx := test.NewCheContextBuilder().Build()

			Expect(Container.Customize(
				cheCtx,
				cheCtx.CheCluster.Namespace,
				containers,
				[]chev2.Container{},
			)).To(Succeed())

			Expect(containers[0].Resources.Limits).ToNot(HaveKey(corev1.ResourceCPU))
			Expect(containers[0].Resources.Limits.Memory().String()).To(Equal("128Mi"))
		})

		It("should set overridden CPU limit for unnamed override of a single container", func() {
			cheCtx := test.NewCheContextBuilder().Build()

			Expect(Container.Customize(
				cheCtx,
				cheCtx.CheCluster.Namespace,
				containers,
				[]chev2.Container{{
					Resources: &chev2.ResourceRequirements{
						Limits: &chev2.ResourceList{
							Cpu: new(resource.MustParse("500m")),
						},
					},
				}},
			)).To(Succeed())

			Expect(containers[0].Resources.Limits.Cpu().String()).To(Equal("500m"))
		})

		It("should match overrides by name for multiple containers", func() {
			cheCtx := test.NewCheContextBuilder().Build()

			containers = append(containers, corev1.Container{
				Name: "sidecar",
				Resources: corev1.ResourceRequirements{
					Limits: corev1.ResourceList{
						corev1.ResourceCPU: resource.MustParse("100m"),
					},
				},
			})

			Expect(Container.Customize(
				cheCtx,
				cheCtx.CheCluster.Namespace,
				containers,
				[]chev2.Container{{
					Name:  "sidecar",
					Image: "custom/sidecar:1.0.0",
					Resources: &chev2.ResourceRequirements{
						Limits: &chev2.ResourceList{
							Cpu: new(resource.MustParse("300m")),
						},
					},
				}},
			)).To(Succeed())

			Expect(containers[0].Resources.Limits).ToNot(HaveKey(corev1.ResourceCPU))
			Expect(containers[0].Image).To(BeEmpty())
			Expect(containers[1].Resources.Limits.Cpu().String()).To(Equal("300m"))
			Expect(containers[1].Image).To(Equal("custom/sidecar:1.0.0"))
		})

		It("should not apply overrides when no name matches for multiple containers", func() {
			cheCtx := test.NewCheContextBuilder().Build()

			containers = append(containers, corev1.Container{
				Name: "sidecar",
				Resources: corev1.ResourceRequirements{
					Limits: corev1.ResourceList{
						corev1.ResourceCPU: resource.MustParse("100m"),
					},
				},
			})

			Expect(Container.Customize(
				cheCtx,
				cheCtx.CheCluster.Namespace,
				containers,
				[]chev2.Container{{
					Name:  "unknown",
					Image: "custom/unknown:1.0.0",
					Resources: &chev2.ResourceRequirements{
						Limits: &chev2.ResourceList{
							Cpu: new(resource.MustParse("300m")),
						},
					},
				}},
			)).To(Succeed())

			Expect(containers[0].Resources.Limits).ToNot(HaveKey(corev1.ResourceCPU))
			Expect(containers[0].Image).To(BeEmpty())
			Expect(containers[1].Resources.Limits).ToNot(HaveKey(corev1.ResourceCPU))
			Expect(containers[1].Image).To(BeEmpty())
		})
	})
})

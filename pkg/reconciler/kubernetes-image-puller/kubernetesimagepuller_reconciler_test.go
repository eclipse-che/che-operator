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

package kubernetesimagepuller

import (
	stderrors "errors"
	"os"
	"path/filepath"
	"slices"

	chev1alpha1 "github.com/che-incubator/kubernetes-image-puller-operator/api/v1alpha1"
	"github.com/eclipse-che/che-operator/pkg/common/cheerrors"
	"github.com/eclipse-che/che-operator/pkg/common/chetypes"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"k8s.io/apimachinery/pkg/api/errors"
	fakediscovery "k8s.io/client-go/discovery/fake"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	chev2 "github.com/eclipse-che/che-operator/api/v2"
	"github.com/eclipse-che/che-operator/pkg/common/chelabels"
	"github.com/eclipse-che/che-operator/pkg/common/infrastructure"
	defaults "github.com/eclipse-che/che-operator/pkg/common/operator-defaults"
	"github.com/eclipse-che/che-operator/pkg/common/test"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

var _ = Describe("KubernetesImagePuller Reconciler", func() {
	type testCase struct {
		cheCluster              *chev2.CheCluster
		initObjects             []client.Object
		testCaseFilePath        string
		expectedImagePullerSpec chev1alpha1.KubernetesImagePullerSpec
	}

	DescribeTable("Reconcile",
		func(tc testCase) {
			test.StartOn(infrastructure.OpenShiftV4)

			cheCtx := test.NewCheContextBuilder().
				WithCheCluster(tc.cheCluster).
				WithObjects(tc.initObjects...).
				Build()

			reconciler := &KubernetesImagePullerReconciler{
				externalImagesProvider: &ImagesProvider{
					imagesStorePath: filepath.Join(os.TempDir(), imagesStoreFileName),
					fetchFunc:       func(url string) ([]byte, error) { return os.ReadFile(tc.testCaseFilePath) },
				},
			}
			Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

			actualImagePuller := &chev1alpha1.KubernetesImagePuller{}
			key := types.NamespacedName{Namespace: "eclipse-che", Name: "eclipse-che-image-puller"}
			err := cheCtx.ClusterAPI.Client.Get(cheCtx.Context, key, actualImagePuller)

			Expect(err).NotTo(HaveOccurred())
			Expect(actualImagePuller.Spec).To(Equal(tc.expectedImagePullerSpec))
		},
		Entry("with defaults",
			testCase{
				cheCluster: &chev2.CheCluster{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "eclipse-che",
						Namespace: "eclipse-che",
					},
					TypeMeta: metav1.TypeMeta{
						APIVersion: "org.eclipse.che/v2",
						Kind:       "CheCluster",
					},
					Spec: chev2.CheClusterSpec{
						Components: chev2.CheClusterComponents{
							ImagePuller: chev2.ImagePuller{
								Enable: true,
							},
						},
					},
				},
				testCaseFilePath: "image-puller-resources-test/imagepuller_testcase_1.json",
				initObjects:      []client.Object{test.NewDWOPod("devworkspace-controller", testProjectCloneImage)},
				expectedImagePullerSpec: chev1alpha1.KubernetesImagePullerSpec{
					DeploymentName: defaultDeploymentName,
					ConfigMapName:  defaultConfigMapName,
					Images: "image-1-0=image_1;image-2-1=image_2;" +
						"project-clone-2=" + testProjectCloneImage + ";" +
						"che--traefik-3=" + defaults.GetGatewayImage(&chev2.CheCluster{}) + ";",
				},
			},
		),
		Entry("with custom configuration",
			testCase{
				cheCluster: &chev2.CheCluster{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "eclipse-che",
						Namespace: "eclipse-che",
					},
					TypeMeta: metav1.TypeMeta{
						APIVersion: "org.eclipse.che/v2",
						Kind:       "CheCluster",
					},
					Spec: chev2.CheClusterSpec{
						Components: chev2.CheClusterComponents{
							ImagePuller: chev2.ImagePuller{
								Enable: true,
								Spec: chev1alpha1.KubernetesImagePullerSpec{
									ConfigMapName:    "custom-config-map",
									ImagePullerImage: "custom-image",
									DeploymentName:   "custom-deployment",
									Images:           "image=image_url;",
								}},
						},
					},
				},
				testCaseFilePath: "image-puller-resources-test/imagepuller_testcase_1.json",
				expectedImagePullerSpec: chev1alpha1.KubernetesImagePullerSpec{
					ConfigMapName:    "custom-config-map",
					ImagePullerImage: "custom-image",
					DeploymentName:   "custom-deployment",
					Images:           "image=image_url;",
				},
			},
		),
		Entry("when KubernetesImagePuller already exists",
			testCase{
				cheCluster: &chev2.CheCluster{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "eclipse-che",
						Namespace: "eclipse-che",
					},
					TypeMeta: metav1.TypeMeta{
						APIVersion: "org.eclipse.che/v2",
						Kind:       "CheCluster",
					},
					Spec: chev2.CheClusterSpec{
						Components: chev2.CheClusterComponents{
							ImagePuller: chev2.ImagePuller{
								Enable: true,
							},
						},
					},
				},
				testCaseFilePath: "image-puller-resources-test/imagepuller_testcase_2.json",
				initObjects: []client.Object{
					&chev1alpha1.KubernetesImagePuller{
						TypeMeta: metav1.TypeMeta{
							APIVersion: chev1alpha1.GroupVersion.String(),
							Kind:       "KubernetesImagePuller",
						},
						ObjectMeta: metav1.ObjectMeta{
							Name:      "eclipse-che-image-puller",
							Namespace: "eclipse-che",
							Labels:    chelabels.GetStandardLabels(componentName),
						},
						Spec: chev1alpha1.KubernetesImagePullerSpec{
							DeploymentName: defaultDeploymentName,
							ConfigMapName:  defaultConfigMapName,
						},
					},
					test.NewDWOPod("devworkspace-controller", testProjectCloneImage),
				},
				expectedImagePullerSpec: chev1alpha1.KubernetesImagePullerSpec{
					DeploymentName: defaultDeploymentName,
					ConfigMapName:  defaultConfigMapName,
					Images: "image-1-0=image_1;image-2-1=image_2;image-3-2=image_3;" +
						"project-clone-3=" + testProjectCloneImage + ";" +
						"che--traefik-4=" + defaults.GetGatewayImage(&chev2.CheCluster{}) + ";",
				},
			},
		),
		Entry("when KubernetesImagePuller already exists and is updated with custom configuration",
			testCase{
				cheCluster: &chev2.CheCluster{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "eclipse-che",
						Namespace: "eclipse-che",
					},
					TypeMeta: metav1.TypeMeta{
						APIVersion: "org.eclipse.che/v2",
						Kind:       "CheCluster",
					},
					Spec: chev2.CheClusterSpec{
						Components: chev2.CheClusterComponents{
							ImagePuller: chev2.ImagePuller{
								Enable: true,
								Spec: chev1alpha1.KubernetesImagePullerSpec{
									ConfigMapName:    "custom-config-map",
									ImagePullerImage: "custom-image",
									DeploymentName:   "custom-deployment",
									Images:           "image=image_url;",
								}},
						},
					},
				},
				testCaseFilePath: "image-puller-resources-test/imagepuller_testcase_1.json",
				initObjects: []client.Object{
					&chev1alpha1.KubernetesImagePuller{
						TypeMeta: metav1.TypeMeta{
							APIVersion: chev1alpha1.GroupVersion.String(),
							Kind:       "KubernetesImagePuller",
						},
						ObjectMeta: metav1.ObjectMeta{
							Name:      "eclipse-che-image-puller",
							Namespace: "eclipse-che",
							Labels:    chelabels.GetStandardLabels(componentName),
						},
						Spec: chev1alpha1.KubernetesImagePullerSpec{
							DeploymentName: defaultDeploymentName,
							ConfigMapName:  defaultConfigMapName,
						},
					},
				},
				expectedImagePullerSpec: chev1alpha1.KubernetesImagePullerSpec{
					ConfigMapName:    "custom-config-map",
					ImagePullerImage: "custom-image",
					DeploymentName:   "custom-deployment",
					Images:           "image=image_url;",
				},
			},
		),
	)

	It("deletes KubernetesImagePuller when disabled", func() {
		test.StartOn(infrastructure.OpenShiftV4)

		cheCluster := &chev2.CheCluster{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "eclipse-che",
				Namespace: "eclipse-che",
			},
			TypeMeta: metav1.TypeMeta{
				APIVersion: "org.eclipse.che/v2",
				Kind:       "CheCluster",
			},
			Spec: chev2.CheClusterSpec{
				Components: chev2.CheClusterComponents{
					ImagePuller: chev2.ImagePuller{
						Enable: false,
					},
				},
			},
		}
		existingImagePuller := &chev1alpha1.KubernetesImagePuller{
			TypeMeta: metav1.TypeMeta{
				APIVersion: chev1alpha1.GroupVersion.String(),
				Kind:       "KubernetesImagePuller",
			},
			ObjectMeta: metav1.ObjectMeta{
				Name:      "eclipse-che-image-puller",
				Namespace: "eclipse-che",
				Labels:    chelabels.GetStandardLabels(componentName),
			},
			Spec: chev1alpha1.KubernetesImagePullerSpec{
				DeploymentName: defaultDeploymentName,
				ConfigMapName:  defaultConfigMapName,
			},
		}

		cheCtx := test.NewCheContextBuilder().
			WithCheCluster(cheCluster).
			WithObjects(existingImagePuller).
			Build()

		reconciler := &KubernetesImagePullerReconciler{
			externalImagesProvider: &ImagesProvider{
				imagesStorePath: filepath.Join(os.TempDir(), imagesStoreFileName),
				fetchFunc: func(url string) ([]byte, error) {
					return os.ReadFile("image-puller-resources-test/imagepuller_testcase_1.json")
				},
			},
		}

		Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

		key := types.NamespacedName{Namespace: "eclipse-che", Name: "eclipse-che-image-puller"}
		err := cheCtx.ClusterAPI.Client.Get(cheCtx.Context, key, &chev1alpha1.KubernetesImagePuller{})
		Expect(errors.IsNotFound(err)).To(BeTrue())
	})

	It("returns RetryError when enabled but KubernetesImagePuller operator is not installed", func() {
		test.StartOn(infrastructure.OpenShiftV4)

		cheCtx := test.NewCheContextBuilder().Build()
		cheCtx.CheCluster.Spec.Components.ImagePuller.Enable = true

		uninstallKubernetesImagePullerOperator(cheCtx)

		reconciler := &KubernetesImagePullerReconciler{
			externalImagesProvider: &ImagesProvider{
				imagesStorePath: filepath.Join(GinkgoT().TempDir(), imagesStoreFileName),
				fetchFunc: func(url string) ([]byte, error) {
					return os.ReadFile("image-puller-resources-test/imagepuller_testcase_1.json")
				},
			},
		}

		result, done, err := reconciler.Reconcile(cheCtx)

		Expect(done).To(BeFalse())
		Expect(result).To(Equal(reconcile.Result{}))
		var retryErr *cheerrors.RetryError
		Expect(stderrors.As(err, &retryErr)).To(BeTrue())

		key := types.NamespacedName{Namespace: "eclipse-che", Name: "eclipse-che-image-puller"}
		Expect(test.ExpectNotFound(key, &chev1alpha1.KubernetesImagePuller{})).To(Succeed())
	})

	It("stores the external images when disabled", func() {
		test.StartOn(infrastructure.OpenShiftV4)

		cheCtx := test.NewCheContextBuilder().Build()
		imagesStorePath := filepath.Join(GinkgoT().TempDir(), imagesStoreFileName)

		reconciler := &KubernetesImagePullerReconciler{
			externalImagesProvider: &ImagesProvider{
				imagesStorePath: imagesStorePath,
				fetchFunc: func(url string) ([]byte, error) {
					return os.ReadFile("image-puller-resources-test/imagepuller_testcase_1.json")
				},
			},
		}

		Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

		content, err := os.ReadFile(imagesStorePath)
		Expect(err).NotTo(HaveOccurred())
		Expect(string(content)).NotTo(BeEmpty())
	})

	It("succeeds when disabled and KubernetesImagePuller operator is not installed", func() {
		test.StartOn(infrastructure.OpenShiftV4)

		cheCtx := test.NewCheContextBuilder().Build()
		uninstallKubernetesImagePullerOperator(cheCtx)

		reconciler := &KubernetesImagePullerReconciler{
			externalImagesProvider: &ImagesProvider{
				imagesStorePath: filepath.Join(GinkgoT().TempDir(), imagesStoreFileName),
				fetchFunc: func(url string) ([]byte, error) {
					return os.ReadFile("image-puller-resources-test/imagepuller_testcase_1.json")
				},
			},
		}

		Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())
	})

	Context("when collecting external images fails", func() {
		key := types.NamespacedName{Namespace: "eclipse-che", Name: "eclipse-che-image-puller"}

		newReconciler := func() *KubernetesImagePullerReconciler {
			return &KubernetesImagePullerReconciler{
				externalImagesProvider: &ImagesProvider{
					imagesStorePath: filepath.Join(GinkgoT().TempDir(), imagesStoreFileName),
					fetchFunc: func(url string) ([]byte, error) {
						return nil, stderrors.New("dashboard is unavailable")
					},
				},
			}
		}

		It("returns an error when failures are not ignored", func() {
			test.StartOn(infrastructure.OpenShiftV4)
			GinkgoT().Setenv("CHE_OPERATOR__GET_EXTERNAL_IMAGES__IGNORE_FAILURES", "false")

			cheCtx := test.NewCheContextBuilder().Build()
			cheCtx.CheCluster.Spec.Components.ImagePuller.Enable = true

			_, done, err := newReconciler().Reconcile(cheCtx)

			Expect(err).To(MatchError(ContainSubstring("dashboard is unavailable")))
			Expect(done).To(BeFalse())
			Expect(test.ExpectNotFound(key, &chev1alpha1.KubernetesImagePuller{})).To(Succeed())
		})

		It("keeps the existing images when failures are ignored", func() {
			test.StartOn(infrastructure.OpenShiftV4)
			GinkgoT().Setenv("CHE_OPERATOR__GET_EXTERNAL_IMAGES__IGNORE_FAILURES", "true")

			cheCtx := test.NewCheContextBuilder().
				WithObjects(newKubernetesImagePuller("existing-0=existing_image;")).
				Build()
			cheCtx.CheCluster.Spec.Components.ImagePuller.Enable = true

			Expect(test.ReconcileTwice(cheCtx, newReconciler().Reconcile)).To(Succeed())

			actualImagePuller := &chev1alpha1.KubernetesImagePuller{}
			Expect(test.ExpectFound(key, actualImagePuller)).To(Succeed())
			Expect(actualImagePuller.Spec.Images).To(Equal("existing-0=existing_image;"))
		})

		It("creates KubernetesImagePuller with no images when failures are ignored", func() {
			test.StartOn(infrastructure.OpenShiftV4)
			GinkgoT().Setenv("CHE_OPERATOR__GET_EXTERNAL_IMAGES__IGNORE_FAILURES", "true")

			cheCtx := test.NewCheContextBuilder().Build()
			cheCtx.CheCluster.Spec.Components.ImagePuller.Enable = true

			Expect(test.ReconcileTwice(cheCtx, newReconciler().Reconcile)).To(Succeed())

			actualImagePuller := &chev1alpha1.KubernetesImagePuller{}
			Expect(test.ExpectFound(key, actualImagePuller)).To(Succeed())
			Expect(actualImagePuller.Spec.Images).To(BeEmpty())
		})

		It("succeeds when disabled, KubernetesImagePuller operator is not installed and failures are ignored", func() {
			test.StartOn(infrastructure.OpenShiftV4)
			GinkgoT().Setenv("CHE_OPERATOR__GET_EXTERNAL_IMAGES__IGNORE_FAILURES", "true")

			cheCtx := test.NewCheContextBuilder().Build()
			uninstallKubernetesImagePullerOperator(cheCtx)

			Expect(test.ReconcileTwice(cheCtx, newReconciler().Reconcile)).To(Succeed())
		})
	})
})

func newKubernetesImagePuller(images string) *chev1alpha1.KubernetesImagePuller {
	return &chev1alpha1.KubernetesImagePuller{
		TypeMeta: metav1.TypeMeta{
			APIVersion: chev1alpha1.GroupVersion.String(),
			Kind:       "KubernetesImagePuller",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:      "eclipse-che-image-puller",
			Namespace: "eclipse-che",
			Labels:    chelabels.GetStandardLabels(componentName),
		},
		Spec: chev1alpha1.KubernetesImagePullerSpec{
			DeploymentName: defaultDeploymentName,
			ConfigMapName:  defaultConfigMapName,
			Images:         images,
		},
	}
}

func uninstallKubernetesImagePullerOperator(cheCtx *chetypes.CheContext) {
	discoveryClient, ok := cheCtx.ClusterAPI.DiscoveryClient.(*fakediscovery.FakeDiscovery)
	Expect(ok).To(BeTrue())

	discoveryClient.Resources = slices.DeleteFunc(
		slices.Clone(discoveryClient.Resources),
		func(resources *metav1.APIResourceList) bool {
			return resources.GroupVersion == chev1alpha1.GroupVersion.String()
		},
	)
}

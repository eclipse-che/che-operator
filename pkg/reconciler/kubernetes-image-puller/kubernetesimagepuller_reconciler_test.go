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
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	chev1alpha1 "github.com/che-incubator/kubernetes-image-puller-operator/api/v1alpha1"
	"github.com/eclipse-che/che-operator/pkg/common/cheerrors"
	"github.com/eclipse-che/che-operator/pkg/common/chetypes"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	fakediscovery "k8s.io/client-go/discovery/fake"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	chev2 "github.com/eclipse-che/che-operator/api/v2"
	"github.com/eclipse-che/che-operator/pkg/common/chelabels"
	"github.com/eclipse-che/che-operator/pkg/common/infrastructure"
	defaults "github.com/eclipse-che/che-operator/pkg/common/operator-defaults"
	"github.com/eclipse-che/che-operator/pkg/common/test"
	"github.com/eclipse-che/che-operator/pkg/common/utils"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const testcase1EditorsFile = "image-puller-resources-test/imagepuller_testcase_1.json"

var _ = Describe("KubernetesImagePuller Reconciler", func() {
	key := types.NamespacedName{Namespace: "eclipse-che", Name: "eclipse-che-image-puller"}

	type testCase struct {
		cheCluster              *chev2.CheCluster
		initObjects             []client.Object
		editorsFile             string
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
				imagesProvider: newTestImagesProvider(cheCtx, tc.editorsFile),
			}
			Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

			actualImagePuller := &chev1alpha1.KubernetesImagePuller{}
			Expect(test.ExpectFound(key, actualImagePuller)).To(Succeed())
			Expect(actualImagePuller.Spec).To(Equal(tc.expectedImagePullerSpec))
		},
		Entry("with defaults",
			testCase{
				cheCluster:  newCheCluster(chev1alpha1.KubernetesImagePullerSpec{}),
				editorsFile: testcase1EditorsFile,
				initObjects: []client.Object{test.NewDWOPod("devworkspace-controller", testProjectCloneImage)},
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
				cheCluster: newCheCluster(chev1alpha1.KubernetesImagePullerSpec{
					ConfigMapName:    "custom-config-map",
					ImagePullerImage: "custom-image",
					DeploymentName:   "custom-deployment",
					Images:           "image=image_url;",
				}),
				editorsFile: testcase1EditorsFile,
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
				cheCluster:  newCheCluster(chev1alpha1.KubernetesImagePullerSpec{}),
				editorsFile: "image-puller-resources-test/imagepuller_testcase_2.json",
				initObjects: []client.Object{
					newKubernetesImagePuller(chev1alpha1.KubernetesImagePullerSpec{}),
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
				cheCluster: newCheCluster(chev1alpha1.KubernetesImagePullerSpec{
					ConfigMapName:    "custom-config-map",
					ImagePullerImage: "custom-image",
					DeploymentName:   "custom-deployment",
					Images:           "image=image_url;",
				}),
				editorsFile: testcase1EditorsFile,
				initObjects: []client.Object{
					newKubernetesImagePuller(chev1alpha1.KubernetesImagePullerSpec{}),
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

	It("updates KubernetesImagePuller when only the custom image puller image changes", func() {
		test.StartOn(infrastructure.OpenShiftV4)

		cheCtx := test.NewCheContextBuilder().
			WithCheCluster(newCheCluster(chev1alpha1.KubernetesImagePullerSpec{ImagePullerImage: "old-image"})).
			Build()

		reconciler := &KubernetesImagePullerReconciler{
			imagesProvider: newTestImagesProvider(cheCtx, testcase1EditorsFile),
		}
		Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

		cheCtx.CheCluster.Spec.Components.ImagePuller.Spec.ImagePullerImage = "new-image"
		Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

		actualImagePuller := &chev1alpha1.KubernetesImagePuller{}
		Expect(test.ExpectFound(key, actualImagePuller)).To(Succeed())
		Expect(actualImagePuller.Spec.ImagePullerImage).To(Equal("new-image"))
	})

	It("keeps the image puller image set by Kubernetes Image Puller operator", func() {
		test.StartOn(infrastructure.OpenShiftV4)

		cheCtx := test.NewCheContextBuilder().
			WithCheCluster(newCheCluster(chev1alpha1.KubernetesImagePullerSpec{})).
			Build()

		reconciler := &KubernetesImagePullerReconciler{
			imagesProvider: newTestImagesProvider(cheCtx, testcase1EditorsFile),
		}
		Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

		// Simulate Kubernetes Image Puller operator setting its default image
		actualImagePuller := &chev1alpha1.KubernetesImagePuller{}
		Expect(test.ExpectFound(key, actualImagePuller)).To(Succeed())

		actualImagePuller.Spec.ImagePullerImage = "default-image"
		Expect(cheCtx.ClusterAPI.Client.Update(cheCtx.Context, actualImagePuller)).To(Succeed())

		Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

		Expect(test.ExpectFound(key, actualImagePuller)).To(Succeed())
		Expect(actualImagePuller.Spec.ImagePullerImage).To(Equal("default-image"))
	})

	It("deletes KubernetesImagePuller when disabled", func() {
		test.StartOn(infrastructure.OpenShiftV4)

		cheCtx := test.NewCheContextBuilder().
			WithObjects(newKubernetesImagePuller(chev1alpha1.KubernetesImagePullerSpec{})).
			Build()

		reconciler := &KubernetesImagePullerReconciler{
			imagesProvider: newTestImagesProvider(cheCtx, testcase1EditorsFile),
		}

		Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())
		Expect(test.ExpectNotFound(key, &chev1alpha1.KubernetesImagePuller{})).To(Succeed())
	})

	It("returns RetryError when enabled but KubernetesImagePuller operator is not installed", func() {
		test.StartOn(infrastructure.OpenShiftV4)

		cheCtx := test.NewCheContextBuilder().Build()
		cheCtx.CheCluster.Spec.Components.ImagePuller.Enable = true

		uninstallKubernetesImagePullerOperator(cheCtx)

		reconciler := &KubernetesImagePullerReconciler{
			imagesProvider: newTestImagesProvider(cheCtx, testcase1EditorsFile),
		}

		result, done, err := reconciler.Reconcile(cheCtx)

		Expect(done).To(BeFalse())
		Expect(result).To(Equal(reconcile.Result{}))
		var retryErr *cheerrors.RetryError
		Expect(stderrors.As(err, &retryErr)).To(BeTrue())
		Expect(test.ExpectNotFound(key, &chev1alpha1.KubernetesImagePuller{})).To(Succeed())
	})

	It("stores the external images when disabled", func() {
		test.StartOn(infrastructure.OpenShiftV4)

		cheCtx := test.NewCheContextBuilder().Build()
		imagesProvider := newTestImagesProvider(cheCtx, testcase1EditorsFile)

		reconciler := &KubernetesImagePullerReconciler{
			imagesProvider: imagesProvider,
		}

		Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

		// No DevWorkspace Operator pod, so no project clone image
		expectedImages := []string{"image_1", "image_2", defaults.GetGatewayImage(&chev2.CheCluster{})}
		slices.Sort(expectedImages)

		content, err := os.ReadFile(imagesProvider.imagesStorePath)
		Expect(err).NotTo(HaveOccurred())
		Expect(string(content)).To(Equal(strings.Join(expectedImages, "\n")))
	})

	It("succeeds when disabled and KubernetesImagePuller operator is not installed", func() {
		test.StartOn(infrastructure.OpenShiftV4)

		cheCtx := test.NewCheContextBuilder().Build()
		uninstallKubernetesImagePullerOperator(cheCtx)

		reconciler := &KubernetesImagePullerReconciler{
			imagesProvider: newTestImagesProvider(cheCtx, testcase1EditorsFile),
		}

		Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())
	})

	Context("when collecting external images fails", func() {
		newReconciler := func() *KubernetesImagePullerReconciler {
			return &KubernetesImagePullerReconciler{
				imagesProvider: &ImagesProvider{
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

		It("deletes KubernetesImagePuller when disabled even if failures are not ignored", func() {
			test.StartOn(infrastructure.OpenShiftV4)
			GinkgoT().Setenv("CHE_OPERATOR__GET_EXTERNAL_IMAGES__IGNORE_FAILURES", "false")

			cheCtx := test.NewCheContextBuilder().
				WithObjects(newKubernetesImagePuller(chev1alpha1.KubernetesImagePullerSpec{
					Images: "existing-0=existing_image;",
				})).
				Build()

			_, done, err := newReconciler().Reconcile(cheCtx)

			Expect(err).To(MatchError(ContainSubstring("dashboard is unavailable")))
			Expect(done).To(BeFalse())
			Expect(test.ExpectNotFound(key, &chev1alpha1.KubernetesImagePuller{})).To(Succeed())
		})

		It("keeps the existing images when failures are ignored", func() {
			test.StartOn(infrastructure.OpenShiftV4)
			GinkgoT().Setenv("CHE_OPERATOR__GET_EXTERNAL_IMAGES__IGNORE_FAILURES", "true")

			cheCtx := test.NewCheContextBuilder().
				WithObjects(newKubernetesImagePuller(chev1alpha1.KubernetesImagePullerSpec{
					Images: "existing-0=existing_image;",
				})).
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

// newTestImagesProvider returns an ImagesProvider that serves editorsFile for the editors URL
// and an empty samples list, and stores the collected images in a per-test temp directory.
func newTestImagesProvider(cheCtx *chetypes.CheContext, editorsFile string) *ImagesProvider {
	editorsURL := getEditorsURL(cheCtx)
	samplesURL := getSamplesURL(cheCtx)

	return &ImagesProvider{
		imagesStorePath: filepath.Join(GinkgoT().TempDir(), imagesStoreFileName),
		fetchFunc: func(url string) ([]byte, error) {
			switch url {
			case editorsURL:
				return os.ReadFile(editorsFile)
			case samplesURL:
				return os.ReadFile("image-puller-resources-test/empty.json")
			default:
				return nil, fmt.Errorf("unexpected url: %s", url)
			}
		},
	}
}

func newCheCluster(imagePullerSpec chev1alpha1.KubernetesImagePullerSpec) *chev2.CheCluster {
	return &chev2.CheCluster{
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
					Spec:   imagePullerSpec,
				},
			},
		},
	}
}

// newKubernetesImagePuller returns an existing KubernetesImagePuller CR,
// with the default ConfigMap and Deployment names unless set in spec.
func newKubernetesImagePuller(spec chev1alpha1.KubernetesImagePullerSpec) *chev1alpha1.KubernetesImagePuller {
	spec.ConfigMapName = utils.ValueOrDef(spec.ConfigMapName, defaultConfigMapName)
	spec.DeploymentName = utils.ValueOrDef(spec.DeploymentName, defaultDeploymentName)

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
		Spec: spec,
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

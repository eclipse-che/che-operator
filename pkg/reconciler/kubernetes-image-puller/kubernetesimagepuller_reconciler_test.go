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
	"fmt"
	"os"
	"path/filepath"

	chev1alpha1 "github.com/che-incubator/kubernetes-image-puller-operator/api/v1alpha1"
	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"k8s.io/apimachinery/pkg/api/errors"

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
		cheCluster          *chev2.CheCluster
		initObjects         []client.Object
		testCaseFilePath    string
		expectedImagePuller *chev1alpha1.KubernetesImagePuller
	}

	newReconciler := func(testCaseFilePath string) *KubernetesImagePullerReconciler {
		return &KubernetesImagePullerReconciler{
			externalImagesProvider: &ImagesProvider{
				imagesStorePath: filepath.Join(os.TempDir(), imagesStoreFileName),
				fetchFunc: func(url string) ([]byte, error) {
					return os.ReadFile(testCaseFilePath)
				},
			},
		}
	}

	DescribeTable("Reconcile",
		func(tc testCase) {
			test.StartOn(infrastructure.OpenShiftV4)

			cheCtx := test.NewCheContextBuilder().
				WithCheCluster(tc.cheCluster).
				WithObjects(tc.initObjects...).
				Build()

			reconciler := newReconciler(tc.testCaseFilePath)
			Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

			actualImagePuller := &chev1alpha1.KubernetesImagePuller{}
			key := types.NamespacedName{Namespace: "eclipse-che", Name: "eclipse-che-image-puller"}
			err := cheCtx.ClusterAPI.Client.Get(cheCtx.Context, key, actualImagePuller)

			if tc.cheCluster.Spec.Components.ImagePuller.Enable {
				Expect(err).NotTo(HaveOccurred())

				diff := cmp.Diff(
					tc.expectedImagePuller,
					actualImagePuller,
					cmpopts.IgnoreFields(metav1.ObjectMeta{}, "ResourceVersion", "OwnerReferences"),
					cmpopts.IgnoreFields(chev1alpha1.KubernetesImagePuller{}, "TypeMeta"))
				Expect(diff).To(BeEmpty(), "expected KubernetesImagePuller and KubernetesImagePuller returned from API server differ (-want, +got): %s", diff)
			} else {
				Expect(errors.IsNotFound(err)).To(BeTrue())
			}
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
				expectedImagePuller: &chev1alpha1.KubernetesImagePuller{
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
						Images: "image-1-0=image_1;image-2-1=image_2;" +
							"project-clone-2=" + testProjectCloneImage + ";" +
							"che--traefik-3=" + defaults.GetGatewayImage(&chev2.CheCluster{}) + ";",
					},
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
				expectedImagePuller: &chev1alpha1.KubernetesImagePuller{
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
						ConfigMapName:    "custom-config-map",
						ImagePullerImage: "custom-image",
						DeploymentName:   "custom-deployment",
						Images:           "image=image_url;",
					},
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
				expectedImagePuller: &chev1alpha1.KubernetesImagePuller{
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
						Images: "image-1-0=image_1;image-2-1=image_2;image-3-2=image_3;" +
							"project-clone-3=" + testProjectCloneImage + ";" +
							"che--traefik-4=" + defaults.GetGatewayImage(&chev2.CheCluster{}) + ";",
					},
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
				expectedImagePuller: &chev1alpha1.KubernetesImagePuller{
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
						ConfigMapName:    "custom-config-map",
						ImagePullerImage: "custom-image",
						DeploymentName:   "custom-deployment",
						Images:           "image=image_url;",
					},
				},
			},
		),
		Entry("by deleting KubernetesImagePuller when disabled",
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
								Enable: false,
							},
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
			},
		),
	)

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

	It("does not block reconciliation when disabled and external images cannot be fetched", func() {
		test.StartOn(infrastructure.OpenShiftV4)

		cheCtx := test.NewCheContextBuilder().Build()

		reconciler := &KubernetesImagePullerReconciler{
			externalImagesProvider: &ImagesProvider{
				imagesStorePath: filepath.Join(GinkgoT().TempDir(), imagesStoreFileName),
				fetchFunc: func(url string) ([]byte, error) {
					return nil, fmt.Errorf("dashboard is not available")
				},
			},
		}

		Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())
	})
})

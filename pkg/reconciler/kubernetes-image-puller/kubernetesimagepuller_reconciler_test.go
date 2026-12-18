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
	"context"
	"os"
	"path/filepath"

	"sigs.k8s.io/controller-runtime/pkg/client"

	chev1alpha1 "github.com/che-incubator/kubernetes-image-puller-operator/api/v1alpha1"
	"github.com/eclipse-che/che-operator/pkg/deploy"
	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"github.com/stretchr/testify/assert"
	"k8s.io/apimachinery/pkg/api/errors"

	"testing"

	chev2 "github.com/eclipse-che/che-operator/api/v2"
	"github.com/eclipse-che/che-operator/pkg/common/constants"
	"github.com/eclipse-che/che-operator/pkg/common/infrastructure"
	defaults "github.com/eclipse-che/che-operator/pkg/common/operator-defaults"
	"github.com/eclipse-che/che-operator/pkg/common/test"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

func TestImagePullerConfiguration(t *testing.T) {
	test.InitializeDefaults(infrastructure.OpenShiftV4)

	type testCase struct {
		name                string
		cheCluster          *chev2.CheCluster
		initObjects         []client.Object
		testCaseFilePath    string
		expectedImagePuller *chev1alpha1.KubernetesImagePuller
	}

	testCases := []testCase{
		{
			name: "case #1: KubernetesImagePuller with defaults",
			cheCluster: InitCheCluster(chev2.ImagePuller{
				Enable: true,
			}),
			testCaseFilePath: "image-puller-resources-test/imagepuller_testcase_1.json",
			initObjects:      []client.Object{test.NewDWOPod("devworkspace-controller", testProjectCloneImage)},
			expectedImagePuller: InitImagePuller(chev1alpha1.KubernetesImagePullerSpec{
				DeploymentName: defaultDeploymentName,
				ConfigMapName:  defaultConfigMapName,
				Images: "image-1-0=image_1;image-2-1=image_2;" +
					"project-clone-2=" + testProjectCloneImage + ";" +
					"che--traefik-3=" + defaults.GetGatewayImage(&chev2.CheCluster{}) + ";",
			}),
		},
		{
			name: "case #2: KubernetesImagePuller with custom configuration",
			cheCluster: InitCheCluster(chev2.ImagePuller{
				Enable: true,
				Spec: chev1alpha1.KubernetesImagePullerSpec{
					ConfigMapName:    "custom-config-map",
					ImagePullerImage: "custom-image",
					DeploymentName:   "custom-deployment",
					Images:           "image=image_url;",
				}}),
			testCaseFilePath: "image-puller-resources-test/imagepuller_testcase_1.json",
			expectedImagePuller: InitImagePuller(chev1alpha1.KubernetesImagePullerSpec{
				ConfigMapName:    "custom-config-map",
				ImagePullerImage: "custom-image",
				DeploymentName:   "custom-deployment",
				Images:           "image=image_url;",
			}),
		},
		{
			name: "case #3: KubernetesImagePuller already exists",
			cheCluster: InitCheCluster(chev2.ImagePuller{
				Enable: true,
			}),
			testCaseFilePath: "image-puller-resources-test/imagepuller_testcase_2.json",
			initObjects: []client.Object{
				InitImagePuller(chev1alpha1.KubernetesImagePullerSpec{
					DeploymentName: defaultDeploymentName,
					ConfigMapName:  defaultConfigMapName,
				}),
				test.NewDWOPod("devworkspace-controller", testProjectCloneImage),
			},
			expectedImagePuller: InitImagePuller(chev1alpha1.KubernetesImagePullerSpec{
				DeploymentName: defaultDeploymentName,
				ConfigMapName:  defaultConfigMapName,
				Images: "image-1-0=image_1;image-2-1=image_2;image-3-2=image_3;" +
					"project-clone-3=" + testProjectCloneImage + ";" +
					"che--traefik-4=" + defaults.GetGatewayImage(&chev2.CheCluster{}) + ";",
			}),
		},
		{
			name: "case #4: KubernetesImagePuller already exists and updated with custom configuration",
			cheCluster: InitCheCluster(chev2.ImagePuller{
				Enable: true,
				Spec: chev1alpha1.KubernetesImagePullerSpec{
					ConfigMapName:    "custom-config-map",
					ImagePullerImage: "custom-image",
					DeploymentName:   "custom-deployment",
					Images:           "image=image_url;",
				}}),
			testCaseFilePath: "image-puller-resources-test/imagepuller_testcase_1.json",
			initObjects: []client.Object{
				InitImagePuller(chev1alpha1.KubernetesImagePullerSpec{
					DeploymentName: defaultDeploymentName,
					ConfigMapName:  defaultConfigMapName,
				}),
			},
			expectedImagePuller: InitImagePuller(chev1alpha1.KubernetesImagePullerSpec{
				ConfigMapName:    "custom-config-map",
				ImagePullerImage: "custom-image",
				DeploymentName:   "custom-deployment",
				Images:           "image=image_url;",
			}),
		},
		{
			name: "case #5: Delete KubernetesImagePuller",
			cheCluster: InitCheCluster(chev2.ImagePuller{
				Enable: false,
			}),
			testCaseFilePath: "image-puller-resources-test/imagepuller_testcase_1.json",
			initObjects: []client.Object{
				InitImagePuller(chev1alpha1.KubernetesImagePullerSpec{
					DeploymentName: defaultDeploymentName,
					ConfigMapName:  defaultConfigMapName,
				}),
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			test.StartOn(infrastructure.OpenShiftV4)

			cheCtx := test.NewCheContextBuilder().WithCheCluster(testCase.cheCluster).WithObjects(testCase.initObjects...).Build()

			ip := &KubernetesImagePullerReconciler{
				externalImages: &ExternalImagesProvider{
					imagesFilePath: filepath.Join(os.TempDir(), externalImagesStoreFileName),
					fetchRawDataFunc: func(url string) ([]byte, error) {
						return os.ReadFile(testCase.testCaseFilePath)
					},
				},
			}

			assert.NoError(t, test.ReconcileTwice(cheCtx, ip.Reconcile))

			actualImagePuller := &chev1alpha1.KubernetesImagePuller{}
			err := cheCtx.ClusterAPI.Client.Get(context.TODO(), types.NamespacedName{Namespace: "eclipse-che", Name: "eclipse-che-image-puller"}, actualImagePuller)
			if testCase.cheCluster.Spec.Components.ImagePuller.Enable {
				assert.NoError(t, err)

				diff := cmp.Diff(
					testCase.expectedImagePuller,
					actualImagePuller,
					cmpopts.IgnoreFields(metav1.ObjectMeta{}, "ResourceVersion", "OwnerReferences"),
					cmpopts.IgnoreFields(chev1alpha1.KubernetesImagePuller{}, "TypeMeta"))
				if diff != "" {
					t.Errorf("Expected KubernetesImagePuller and KubernetesImagePuller returned from API server differ (-want, +got): %v", diff)
				}
			} else {
				assert.True(t, errors.IsNotFound(err))
			}
		})
	}
}

func InitCheCluster(imagePuller chev2.ImagePuller) *chev2.CheCluster {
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
				KubernetesImagePullerReconciler: imagePuller,
			},
		},
	}
}

func InitImagePuller(kubernetesImagePullerSpec chev1alpha1.KubernetesImagePullerSpec) *chev1alpha1.KubernetesImagePuller {
	return &chev1alpha1.KubernetesImagePuller{
		TypeMeta: metav1.TypeMeta{
			APIVersion: chev1alpha1.GroupVersion.String(),
			Kind:       "KubernetesImagePuller",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:      "eclipse-che-image-puller",
			Namespace: "eclipse-che",
			Labels: map[string]string{
				constants.KubernetesComponentLabelKey: constants.KubernetesImagePullerComponentName,
				constants.KubernetesPartOfLabelKey:    constants.CheEclipseOrg,
				constants.KubernetesManagedByLabelKey: deploy.GetManagedByLabel(),
			},
		},
		Spec: kubernetesImagePullerSpec,
	}
}

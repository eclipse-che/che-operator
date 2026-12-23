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
	"strings"

	chev2 "github.com/eclipse-che/che-operator/api/v2"
	"github.com/eclipse-che/che-operator/pkg/common/chetypes"
	"github.com/eclipse-che/che-operator/pkg/common/infrastructure"
	defaults "github.com/eclipse-che/che-operator/pkg/common/operator-defaults"
	"github.com/eclipse-che/che-operator/pkg/common/test"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const testProjectCloneImage = "quay.io/devfile/project-clone:next"

var _ = Describe("CollectAndCacheImages", func() {
	type testCase struct {
		editorsFile      string
		samplesFile      string
		initObjects      []client.Object
		gatewayContainer *chev2.Container
		expectedImages   []string
	}

	newImagesProvider := func(cheCtx *chetypes.CheContext, tc testCase, tempDir string) *ImagesProvider {
		editorsURL := getEditorsURL(cheCtx)
		samplesURL := getSamplesURL(cheCtx)

		return &ImagesProvider{
			imagesStorePath: filepath.Join(tempDir, imagesStoreFileName),
			fetchFunc: func(url string) ([]byte, error) {
				switch url {
				case editorsURL:
					return os.ReadFile(tc.editorsFile)
				case samplesURL:
					return os.ReadFile(tc.samplesFile)
				case "sample_1_url":
					return os.ReadFile("image-puller-resources-test/sample_1.yaml")
				case "sample_2_url":
					return os.ReadFile("image-puller-resources-test/sample_2.yaml")
				default:
					return []byte{}, fmt.Errorf("unexpected url: %s", url)
				}
			},
		}
	}

	DescribeTable("",
		func(tc testCase) {
			test.StartOn(infrastructure.OpenShiftV4)

			tempDir := GinkgoT().TempDir()

			cheCtx := test.NewCheContextBuilder().WithObjects(tc.initObjects...).Build()
			cheCtx.CheCluster.Spec.DevEnvironments.GatewayContainer = tc.gatewayContainer

			images, err := newImagesProvider(cheCtx, tc, tempDir).CollectAndCacheImages(cheCtx)
			Expect(err).NotTo(HaveOccurred())
			Expect(images).To(Equal(tc.expectedImages))

			data, err := os.ReadFile(filepath.Join(tempDir, imagesStoreFileName))
			Expect(err).NotTo(HaveOccurred())
			Expect(string(data)).To(Equal(strings.Join(tc.expectedImages, "\n")))
		},
		Entry("returns editors, samples and infrastructure images",
			testCase{
				editorsFile: "image-puller-resources-test/editors.json",
				samplesFile: "image-puller-resources-test/samples.json",
				initObjects: []client.Object{test.NewDWOPod("devworkspace-controller", testProjectCloneImage)},
				expectedImages: []string{
					"image_1",
					"image_2",
					"image_3",
					testProjectCloneImage,
					defaults.GetGatewayImage(&chev2.CheCluster{}),
				},
			},
		),
		Entry("returns only infrastructure images when editors and samples are empty",
			testCase{
				editorsFile: "image-puller-resources-test/empty.json",
				samplesFile: "image-puller-resources-test/empty.json",
				initObjects: []client.Object{test.NewDWOPod("devworkspace-controller", testProjectCloneImage)},
				expectedImages: []string{
					testProjectCloneImage,
					defaults.GetGatewayImage(&chev2.CheCluster{}),
				},
			},
		),
		Entry("returns only the gateway image when there is no DevWorkspace Operator pod",
			testCase{
				editorsFile:    "image-puller-resources-test/empty.json",
				samplesFile:    "image-puller-resources-test/empty.json",
				expectedImages: []string{defaults.GetGatewayImage(&chev2.CheCluster{})},
			},
		),
		Entry("returns the devEnvironments gateway container image",
			testCase{
				editorsFile:      "image-puller-resources-test/empty.json",
				samplesFile:      "image-puller-resources-test/empty.json",
				gatewayContainer: &chev2.Container{Image: "gateway:devenvironments"},
				expectedImages:   []string{"gateway:devenvironments"},
			},
		),
	)
})

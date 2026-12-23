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
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/eclipse-che/che-operator/pkg/common/chetypes"
	"github.com/eclipse-che/che-operator/pkg/common/dwo"
	"github.com/eclipse-che/che-operator/pkg/common/utils"
	"github.com/eclipse-che/che-operator/pkg/deploy/gateway"
	"sigs.k8s.io/yaml"

	defaults "github.com/eclipse-che/che-operator/pkg/common/operator-defaults"
)

const imagesStoreFileName = "external_images.txt"

// httpClient is shared across requests, so keep-alive connections to the dashboard are reused
// and idle ones are closed after IdleConnTimeout.
var httpClient = &http.Client{
	Transport: &http.Transport{
		IdleConnTimeout: 30 * time.Second,
	},
	Timeout: 5 * time.Second,
}

type ImagesProvider struct {
	// Path to store retrieved external images
	imagesStorePath string

	// fetchFunc fetches the content at url; tests replace it with a stub.
	fetchFunc func(url string) ([]byte, error)
}

func NewImagesProvider() *ImagesProvider {
	p := &ImagesProvider{
		imagesStorePath: filepath.Join(os.TempDir(), imagesStoreFileName),
		fetchFunc:       httpGet,
	}
	return p
}

func (p *ImagesProvider) CollectAndCacheImages(cheCtx *chetypes.CheContext) ([]string, error) {
	images, err := p.collectImages(cheCtx)
	if err != nil {
		return []string{}, err
	}

	err = p.cacheImages(images)
	if err != nil {
		return []string{}, err
	}

	return images, nil
}

func (p *ImagesProvider) collectImages(cheCtx *chetypes.CheContext) ([]string, error) {
	editorsImages, err := p.fetchEditorImages(cheCtx)
	if err != nil {
		return []string{}, err
	}

	samplesImages, err := p.fetchSampleImages(cheCtx)
	if err != nil {
		return []string{}, err
	}

	workspaceInfrastructureImages, err := p.fetchWorkspaceInfrastructureImages(cheCtx)
	if err != nil {
		return []string{}, fmt.Errorf("failed to fetch workspace infrastructure images: %w", err)
	}

	var images []string
	images = append(images, editorsImages...)
	images = append(images, samplesImages...)
	images = append(images, workspaceInfrastructureImages...)
	sort.Strings(images)
	images = slices.Compact(images)

	return images, nil
}

func (p *ImagesProvider) cacheImages(images []string) error {
	return os.WriteFile(p.imagesStorePath, []byte(strings.Join(images, "\n")), 0644)
}

// fetchSampleImages fetches list of images from samples:
// 1. reads list of samples from the given endpoint (json objects array)
// 2. parses them and retrieves urls to a devfile
// 3. read and parses devfiles (yaml) and return images
func (p *ImagesProvider) fetchSampleImages(cheCtx *chetypes.CheContext) ([]string, error) {
	url := getSamplesURL(cheCtx)

	rawData, err := p.fetchFunc(url)
	if err != nil {
		return []string{}, err
	}

	urls, err := p.extractDevfileURLs(rawData)
	if err != nil {
		return []string{}, err
	}

	sampleImages := make([]string, 0)
	for _, url := range urls {
		rawData, err = p.fetchFunc(url)
		if err != nil {
			return []string{}, err
		}

		images, err := p.parseDevfileImages(rawData)
		if err != nil {
			return []string{}, err
		}

		sampleImages = append(sampleImages, images...)
	}

	return sampleImages, nil
}

// extractDevfileURLs parses samples to collect urls to devfiles
func (p *ImagesProvider) extractDevfileURLs(rawData []byte) ([]string, error) {
	if len(rawData) == 0 {
		return []string{}, nil
	}

	var samples []interface{}
	if err := json.Unmarshal(rawData, &samples); err != nil {
		return []string{}, err
	}

	urls := make([]string, 0)

	for i := range samples {
		sample, ok := samples[i].(map[string]interface{})
		if !ok {
			continue
		}

		url, ok := sample["url"].(string)
		if ok {
			urls = append(urls, url)
		}
	}

	return urls, nil
}

// parseDevfileImages parses a devfile represented as yaml to collect images
func (p *ImagesProvider) parseDevfileImages(rawData []byte) ([]string, error) {
	var devfile map[string]interface{}
	if err := yaml.Unmarshal(rawData, &devfile); err != nil {
		return []string{}, err
	}

	return p.extractContainerImages(devfile), nil
}

// fetchEditorImages fetches list of images from editors:
// 1. reads list of devfile editors from the given endpoint (json objects array)
// 2. parses them and return images
func (p *ImagesProvider) fetchEditorImages(cheCtx *chetypes.CheContext) ([]string, error) {
	url := getEditorsURL(cheCtx)

	rawData, err := p.fetchFunc(url)
	if err != nil {
		return []string{}, err
	}

	images, err := p.parseEditorDevfiles(rawData)
	if err != nil {
		return []string{}, err
	}

	return images, nil
}

// parseEditorDevfiles parses editor devfiles represented as a json array to collect images
func (p *ImagesProvider) parseEditorDevfiles(rawData []byte) ([]string, error) {
	if len(rawData) == 0 {
		return []string{}, nil
	}

	var devfiles []interface{}
	if err := json.Unmarshal(rawData, &devfiles); err != nil {
		return []string{}, err
	}

	images := make([]string, 0)

	for i := range devfiles {
		devfile, ok := devfiles[i].(map[string]interface{})
		if !ok {
			continue
		}

		images = append(images, p.extractContainerImages(devfile)...)
	}

	return images, nil
}

// fetchWorkspaceInfrastructureImages fetches list of images that are added to every workspace pod
// and therefore are not referenced by any editor or sample devfile:
// 1. the gateway sidecar
// 2. the project clone init container
func (p *ImagesProvider) fetchWorkspaceInfrastructureImages(cheCtx *chetypes.CheContext) ([]string, error) {
	gatewayImage := gateway.GetWorkspaceGatewayImage(cheCtx.CheCluster)

	// Workspaces get this override applied by deploy.OverrideContainer in the routing solver.
	if gatewayContainer := cheCtx.CheCluster.Spec.DevEnvironments.GatewayContainer; gatewayContainer != nil {
		gatewayImage = utils.ValueOrDef(gatewayContainer.Image, gatewayImage)
	}

	images := []string{gatewayImage}

	projectCloneImage, err := dwo.GetProjectCloneImage(cheCtx)
	if err != nil {
		return []string{}, fmt.Errorf("failed to get project clone image: %w", err)
	}

	if projectCloneImage != "" {
		images = append(images, projectCloneImage)
	}

	return images, nil
}

// extractContainerImages retrieves images from container components of the devfile.
func (p *ImagesProvider) extractContainerImages(devfile map[string]interface{}) []string {
	devfileImages := make([]string, 0)

	components, ok := devfile["components"].([]interface{})
	if !ok {
		return []string{}
	}

	for k := range components {
		component, ok := components[k].(map[string]interface{})
		if !ok {
			continue
		}

		container, ok := component["container"].(map[string]interface{})
		if !ok {
			continue
		}

		if image, ok := container["image"].(string); ok {
			devfileImages = append(devfileImages, image)
		}
	}

	return devfileImages
}

func getDashboardBaseInternalURL(cheCtx *chetypes.CheContext) string {
	namespace := cheCtx.CheCluster.Namespace
	serviceName := defaults.GetCheFlavor() + "-dashboard"
	return fmt.Sprintf("http://%s.%s.svc:8080/dashboard/api", serviceName, namespace)
}

func getEditorsURL(cheCtx *chetypes.CheContext) string {
	return fmt.Sprintf("%s/editors", getDashboardBaseInternalURL(cheCtx))
}

func getSamplesURL(cheCtx *chetypes.CheContext) string {
	return fmt.Sprintf("%s/airgap-sample", getDashboardBaseInternalURL(cheCtx))
}

func httpGet(url string) ([]byte, error) {
	request, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return []byte{}, err
	}

	response, err := httpClient.Do(request)
	if err != nil {
		return []byte{}, err
	}

	defer func() {
		if err := response.Body.Close(); err != nil {
			logger.Error(err, "unable to close response body")
		}
	}()

	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return []byte{}, fmt.Errorf("unexpected status code %d for URL %s", response.StatusCode, url)
	}

	rawData, err := io.ReadAll(response.Body)
	if err != nil {
		return []byte{}, err
	}

	return rawData, nil
}

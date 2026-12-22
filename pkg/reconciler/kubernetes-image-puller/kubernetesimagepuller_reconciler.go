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
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/eclipse-che/che-operator/pkg/common/cheerrors"
	"github.com/eclipse-che/che-operator/pkg/common/chelabels"
	"github.com/eclipse-che/che-operator/pkg/common/chetypes"
	"github.com/eclipse-che/che-operator/pkg/common/infrastructure"
	"github.com/eclipse-che/che-operator/pkg/common/utils"
	"github.com/eclipse-che/che-operator/pkg/provision/resources"
	"github.com/eclipse-che/che-operator/pkg/reconciler"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/validation"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	ctrl "sigs.k8s.io/controller-runtime"

	chev1alpha1 "github.com/che-incubator/kubernetes-image-puller-operator/api/v1alpha1"
)

var (
	logger = ctrl.Log.WithName("kubernetes-image-puller")
)

const (
	componentName = "kubernetes-image-puller"

	defaultConfigMapName  = "k8s-image-puller"
	defaultDeploymentName = "kubernetes-image-puller"
)

type KubernetesImagePullerReconciler struct {
	reconciler.Reconcilable

	// externalImagesProvider is exposed for testing purpose only.
	// When nil, a default provider is created on each sync.
	externalImagesProvider *ImagesProvider
}

func NewReconciler() *KubernetesImagePullerReconciler {
	return &KubernetesImagePullerReconciler{}
}

func (r *KubernetesImagePullerReconciler) Reconcile(cheCtx *chetypes.CheContext) (reconcile.Result, bool, error) {
	//images, err := r.getImagesProvider().Get(cheCtx)
	//if err != nil {
	//	// Previously, failures to get external images didn't block reconciliation.
	//	// Actually it should not happen, because all requests go to dashboard service (not external url).
	//	// Added a workaround env var to ignore failures in case of any possible issues.
	//	ignoreGetExternalImagesFailures := os.Getenv("CHE_OPERATOR__GET_EXTERNAL_IMAGES__IGNORE_FAILURES")
	//	if ignoreGetExternalImagesFailures == "true" {
	//		logger.Error(err, "Failed to collect default images for Kubernetes Image Puller, continuing because CHE_OPERATOR__GET_EXTERNAL_IMAGES__IGNORE_FAILURES is set")
	//	} else {
	//		return reconcile.Result{}, false, err
	//	}
	//}

	if !cheCtx.CheCluster.Spec.Components.ImagePuller.Enable {
		if err := r.deleteAll(cheCtx); err != nil {
			return reconcile.Result{}, false, err
		}
	}

	// Always collect the default images, even when spec.images is set in the CheCluster
	// or the image puller is disabled: the list is stored in /tmp/external_images.txt,
	// which admins read to build their own image list (see che-docs).
	images, err := r.collectAndCacheImages(cheCtx)
	if err != nil {
		return reconcile.Result{}, false, err
	}

	if cheCtx.CheCluster.Spec.Components.ImagePuller.Enable {
		if err := r.syncAll(cheCtx, images); err != nil {
			return reconcile.Result{},
				false,
				fmt.Errorf("failed to reconcile KubernetesImagePuller: %w", err)
		}
	}

	return reconcile.Result{}, true, nil
}

func (r *KubernetesImagePullerReconciler) Finalize(cheCtx *chetypes.CheContext) error {
	return r.deleteAll(cheCtx)
}

func (r *KubernetesImagePullerReconciler) deleteAll(cheCtx *chetypes.CheContext) error {
	if !infrastructure.IsKubernetesImagePullerEnabled(cheCtx.ClusterAPI.DiscoveryClient) {
		return nil
	}

	return resources.KubernetesImagePuller.Delete(cheCtx, getResourceName(cheCtx), cheCtx.CheCluster.Namespace)
}

func (r *KubernetesImagePullerReconciler) syncAll(cheCtx *chetypes.CheContext, images []string) error {
	if !infrastructure.IsKubernetesImagePullerEnabled(cheCtx.ClusterAPI.DiscoveryClient) {
		return &cheerrors.RetryError{
			Err:          errors.New("KubernetesImagePuller operator is not installed. Install it before setting spec.components.imagePuller.enable to true"),
			RequeueAfter: 10 * time.Second,
		}
	}

	kip := &chev1alpha1.KubernetesImagePuller{
		TypeMeta: metav1.TypeMeta{
			Kind:       "KubernetesImagePuller",
			APIVersion: chev1alpha1.GroupVersion.String(),
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:      getResourceName(cheCtx),
			Namespace: cheCtx.CheCluster.Namespace,
			Labels:    chelabels.GetStandardLabels(componentName),
		},
		Spec: *cheCtx.CheCluster.Spec.Components.ImagePuller.Spec.DeepCopy(),
	}

	// Set default values to avoid syncing object on every loop
	// See https://github.com/che-incubator/kubernetes-image-puller-operator/blob/main/controllers/kubernetesimagepuller_controller.go
	kip.Spec.ConfigMapName = utils.ValueOrDef(kip.Spec.ConfigMapName, defaultConfigMapName)
	kip.Spec.DeploymentName = utils.ValueOrDef(kip.Spec.DeploymentName, defaultDeploymentName)
	if strings.TrimSpace(kip.Spec.Images) == "" {
		kip.Spec.Images = convertToSpecField(images)
	}

	return resources.KubernetesImagePuller.Sync(cheCtx, kip)
}

func (r *KubernetesImagePullerReconciler) collectAndCacheImages(cheCtx *chetypes.CheContext) ([]string, error) {
	images, err := r.getImagesProvider().CollectAndCacheImages(cheCtx)
	if err != nil {
		// Previously, failures to get external images didn't block reconciliation.
		// Actually it should not happen, because all requests go to dashboard service (not external url).
		// Added a workaround env var to ignore failures in case of any possible issues.
		ignoreGetExternalImagesFailures := os.Getenv("CHE_OPERATOR__GET_EXTERNAL_IMAGES__IGNORE_FAILURES")
		if ignoreGetExternalImagesFailures == "true" {
			logger.Error(err, "Failed to collect default images for Kubernetes Image Puller, continuing because CHE_OPERATOR__GET_EXTERNAL_IMAGES__IGNORE_FAILURES is set")
		} else {
			return nil, err
		}
	}

	return images, nil
}

func (r *KubernetesImagePullerReconciler) getImagesProvider() *ImagesProvider {
	if r.externalImagesProvider != nil {
		return r.externalImagesProvider
	}

	return NewImagesProvider()
}

func getResourceName(cheCtx *chetypes.CheContext) string {
	return cheCtx.CheCluster.Name + "-image-puller"
}

func convertToSpecField(images []string) string {
	specField := ""
	for index, image := range images {
		imageName, _ := utils.GetImageNameAndTag(image)
		imageNameEntries := strings.Split(imageName, "/")
		name, err := convertToRFC1123(imageNameEntries[len(imageNameEntries)-1])
		if err != nil {
			name = "image"
		}

		// Adding index makes the name unique
		specField += fmt.Sprintf("%s-%d=%s;", name, index, image)
	}

	return specField
}

// convertToRFC1123 converts input string to RFC 1123 format ([a-z0-9]([-a-z0-9]*[a-z0-9])?) max 63 characters, if possible
func convertToRFC1123(str string) (string, error) {
	result := strings.ToLower(str)
	if len(str) > validation.DNS1123LabelMaxLength {
		result = result[:validation.DNS1123LabelMaxLength]
	}

	// Remove illegal trailing characters
	i := len(result) - 1
	for i >= 0 && !isRFC1123Char(result[i]) {
		i -= 1
	}
	result = result[:i+1]

	result = strings.ReplaceAll(result, "_", "-")

	if errs := validation.IsDNS1123Label(result); len(errs) > 0 {
		return "", fmt.Errorf("cannot convert the following string to RFC 1123 format: %s", str)
	}
	return result, nil
}

func isRFC1123Char(ch byte) bool {
	errs := validation.IsDNS1123Label(string(ch))
	return len(errs) == 0
}

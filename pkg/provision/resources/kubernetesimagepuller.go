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
	"github.com/eclipse-che/che-operator/pkg/common/chetypes"
	"github.com/eclipse-che/che-operator/pkg/provision/syncher"
	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"

	chev1alpha1 "github.com/che-incubator/kubernetes-image-puller-operator/api/v1alpha1"
)

var KubernetesImagePuller = &kubernetesImagePullerHandler{
	suppressDiff:       false,
	allowForceRecreate: false,
	diff: cmp.Options{
		cmpopts.IgnoreFields(chev1alpha1.KubernetesImagePuller{}, "TypeMeta", "Status"),
		// Kubernetes Image Puller operator <= 1.1.1 writes its default image into an empty field,
		// so comparing it would revert that default on every reconcile.
		// As a consequence, changing only spec.imagePullerImage is not propagated to an existing CR.
		cmpopts.IgnoreFields(chev1alpha1.KubernetesImagePullerSpec{}, "ImagePullerImage"),
	},
}

type kubernetesImagePullerHandler struct {
	suppressDiff       bool
	allowForceRecreate bool
	diff               cmp.Options
}

func (h *kubernetesImagePullerHandler) Sync(cheCtx *chetypes.CheContext, imagePuller *chev1alpha1.KubernetesImagePuller) error {
	return syncher.SyncObject(
		cheCtx,
		imagePuller,
		h.diff,
		h.suppressDiff,
		h.allowForceRecreate,
	)
}

func (h *kubernetesImagePullerHandler) Delete(cheCtx *chetypes.CheContext, name string, namespace string) error {
	return syncher.Delete(
		cheCtx,
		name,
		namespace,
		&chev1alpha1.KubernetesImagePuller{},
	)
}

func (h *kubernetesImagePullerHandler) Get(cheCtx *chetypes.CheContext, name string, namespace string, imagePuller *chev1alpha1.KubernetesImagePuller) (bool, error) {
	return syncher.GetObject(
		cheCtx,
		name,
		namespace,
		imagePuller,
	)
}

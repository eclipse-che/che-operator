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
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
)

var PVC = &persistentVolumeClaimHandler{
	suppressDiff:       false,
	allowForceRecreate: false,
	diff: cmp.Options{
		cmpopts.IgnoreFields(corev1.PersistentVolumeClaim{}, "TypeMeta", "Status"),
		cmp.Comparer(func(x, y corev1.PersistentVolumeClaimSpec) bool {
			return cmp.Equal(x.AccessModes, y.AccessModes) &&
				cmp.Equal(x.Resources, y.Resources, cmp.Comparer(func(a, b resource.Quantity) bool {
					return a.Cmp(b) == 0
				}))
		}),
	},
}

type persistentVolumeClaimHandler struct {
	suppressDiff       bool
	allowForceRecreate bool
	diff               cmp.Options
}

func (h *persistentVolumeClaimHandler) Sync(cheCtx *chetypes.CheContext, pvc *corev1.PersistentVolumeClaim) error {
	return syncher.SyncObject(
		cheCtx,
		pvc,
		h.diff,
		h.suppressDiff,
		h.allowForceRecreate,
	)
}

func (h *persistentVolumeClaimHandler) Create(cheCtx *chetypes.CheContext, pvc *corev1.PersistentVolumeClaim) error {
	return syncher.Create(
		cheCtx,
		pvc,
	)
}

func (h *persistentVolumeClaimHandler) Get(cheCtx *chetypes.CheContext, name string, namespace string, pvc *corev1.PersistentVolumeClaim) (bool, error) {
	return syncher.GetObject(
		cheCtx,
		name,
		namespace,
		pvc,
	)
}

func (h *persistentVolumeClaimHandler) Delete(cheCtx *chetypes.CheContext, name string, namespace string) error {
	return syncher.Delete(
		cheCtx,
		name,
		namespace,
		&corev1.PersistentVolumeClaim{},
	)
}

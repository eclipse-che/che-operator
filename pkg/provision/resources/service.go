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
)

var Service = &serviceHandler{
	suppressDiff:       false,
	allowForceRecreate: true,
	diff: cmp.Options{
		cmpopts.IgnoreFields(corev1.Service{}, "TypeMeta"),
		cmp.Comparer(func(x, y corev1.ServiceSpec) bool {
			return cmp.Equal(x.Selector, y.Selector) &&
				cmp.Equal(x.Ports, y.Ports, cmpopts.IgnoreFields(corev1.ServicePort{}, "NodePort", "AppProtocol"))
		}),
	},
}

type serviceHandler struct {
	suppressDiff       bool
	allowForceRecreate bool
	diff               cmp.Options
}

func (h *serviceHandler) Sync(cheCtx *chetypes.CheContext, service *corev1.Service) error {
	return syncher.SyncObject(
		cheCtx,
		service,
		h.diff,
		h.suppressDiff,
		h.allowForceRecreate,
	)
}

func (h *serviceHandler) Get(cheCtx *chetypes.CheContext, name string, namespace string, service *corev1.Service) (bool, error) {
	return syncher.GetObject(
		cheCtx,
		name,
		namespace,
		service,
	)
}

func (h *serviceHandler) Delete(cheCtx *chetypes.CheContext, name string, namespace string) error {
	return syncher.Delete(cheCtx, name, namespace, &corev1.Service{})
}

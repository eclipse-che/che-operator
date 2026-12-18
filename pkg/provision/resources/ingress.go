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
	networking "k8s.io/api/networking/v1"
)

var Ingress = &ingressHandler{
	suppressDiff:       false,
	allowForceRecreate: true,
	diff: cmp.Options{
		cmpopts.IgnoreFields(networking.Ingress{}, "TypeMeta", "Status"),
		cmpopts.IgnoreFields(networking.HTTPIngressPath{}, "PathType"),
	},
}

type ingressHandler struct {
	suppressDiff       bool
	allowForceRecreate bool
	diff               cmp.Options
}

func (h *ingressHandler) Sync(cheCtx *chetypes.CheContext, ingress *networking.Ingress) error {
	return syncher.SyncObject(
		cheCtx,
		ingress,
		h.diff,
		h.suppressDiff,
		h.allowForceRecreate,
	)
}

func (h *ingressHandler) Get(cheCtx *chetypes.CheContext, name string, namespace string, ingress *networking.Ingress) (bool, error) {
	return syncher.GetObject(
		cheCtx,
		name,
		namespace,
		ingress,
	)
}

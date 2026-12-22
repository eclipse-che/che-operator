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
	controllerv1alpha1 "github.com/devfile/devworkspace-operator/apis/controller/v1alpha1"
	"github.com/eclipse-che/che-operator/pkg/common/chetypes"
	"github.com/eclipse-che/che-operator/pkg/provision/syncher"
	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
)

var DWOC = &dwocHandler{
	suppressDiff:       false,
	allowForceRecreate: false,
	diff: cmp.Options{
		cmpopts.IgnoreFields(controllerv1alpha1.DevWorkspaceOperatorConfig{}, "TypeMeta"),
	},
}

type dwocHandler struct {
	suppressDiff       bool
	allowForceRecreate bool
	diff               cmp.Options
}

func (h *dwocHandler) Sync(cheCtx *chetypes.CheContext, dwoc *controllerv1alpha1.DevWorkspaceOperatorConfig) error {
	return syncher.SyncObject(
		cheCtx,
		dwoc,
		h.diff,
		h.suppressDiff,
		h.allowForceRecreate,
	)
}

func (h *dwocHandler) Get(cheCtx *chetypes.CheContext, name string, namespace string, dwoc *controllerv1alpha1.DevWorkspaceOperatorConfig) (bool, error) {
	return syncher.GetObject(
		cheCtx,
		name,
		namespace,
		dwoc,
	)
}

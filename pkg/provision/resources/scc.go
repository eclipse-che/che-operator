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
	securityv1 "github.com/openshift/api/security/v1"
)

var Scc = &sccHandler{
	suppressDiff:       false,
	allowForceRecreate: false,
	diff: cmp.Options{
		cmpopts.IgnoreFields(securityv1.SecurityContextConstraints{}, "TypeMeta", "Priority"),
	},
}

type sccHandler struct {
	suppressDiff       bool
	allowForceRecreate bool
	diff               cmp.Options
}

func (h *sccHandler) Sync(cheCtx *chetypes.CheContext, scc *securityv1.SecurityContextConstraints) error {
	return syncher.SyncObject(
		cheCtx,
		scc,
		h.diff,
		h.suppressDiff,
		h.allowForceRecreate,
	)
}

func (h *sccHandler) Create(cheCtx *chetypes.CheContext, scc *securityv1.SecurityContextConstraints) error {
	return syncher.Create(
		cheCtx,
		scc,
	)
}

func (h *sccHandler) Get(cheCtx *chetypes.CheContext, name string, scc *securityv1.SecurityContextConstraints) (bool, error) {
	return syncher.GetObject(
		cheCtx,
		name,
		"",
		scc,
	)
}

func (h *sccHandler) Delete(cheCtx *chetypes.CheContext, name string) error {
	return syncher.Delete(
		cheCtx,
		name,
		"",
		&securityv1.SecurityContextConstraints{},
	)
}

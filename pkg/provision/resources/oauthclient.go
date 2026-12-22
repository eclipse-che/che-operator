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
	oauth "github.com/openshift/api/oauth/v1"
)

var OAuthClient = &oAuthClientHandler{
	suppressDiff:       true,
	allowForceRecreate: false,
	diff: cmp.Options{
		cmpopts.IgnoreFields(oauth.OAuthClient{}, "TypeMeta"),
	},
}

type oAuthClientHandler struct {
	suppressDiff       bool
	allowForceRecreate bool
	diff               cmp.Options
}

func (h *oAuthClientHandler) Sync(cheCtx *chetypes.CheContext, oAuthClient *oauth.OAuthClient) error {
	return syncher.SyncObject(
		cheCtx,
		oAuthClient,
		h.diff,
		h.suppressDiff,
		h.allowForceRecreate,
	)
}

func (h *oAuthClientHandler) Get(cheCtx *chetypes.CheContext, name string, oAuthClient *oauth.OAuthClient) (bool, error) {
	return syncher.GetObject(
		cheCtx,
		name,
		"",
		oAuthClient,
	)
}

func (h *oAuthClientHandler) Delete(cheCtx *chetypes.CheContext, name string) error {
	return syncher.Delete(cheCtx, name, "", &oauth.OAuthClient{})
}

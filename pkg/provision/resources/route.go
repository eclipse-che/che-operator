//
// Copyright (c) 2019-2027 Red Hat, Inc.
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
	routev1 "github.com/openshift/api/route/v1"
)

var Route = &routeHandler{
	// Route may embed the TLS key and certificate from a Secret, so the diff is suppressed to keep them out of logs.
	suppressDiff:       true,
	allowForceRecreate: true,
	diff: cmp.Options{
		cmpopts.IgnoreFields(routev1.Route{}, "TypeMeta", "Status"),
	},
}

type routeHandler struct {
	suppressDiff       bool
	allowForceRecreate bool
	diff               cmp.Options
}

func (h *routeHandler) Sync(cheCtx *chetypes.CheContext, route *routev1.Route) error {
	return syncher.SyncObject(
		cheCtx,
		route,
		h.diff,
		h.suppressDiff,
		h.allowForceRecreate,
	)
}

func (h *routeHandler) Get(cheCtx *chetypes.CheContext, name string, namespace string, route *routev1.Route) (bool, error) {
	return syncher.GetObject(
		cheCtx,
		name,
		namespace,
		route,
	)
}

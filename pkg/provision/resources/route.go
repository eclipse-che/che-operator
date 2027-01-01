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
	"maps"
	"slices"

	"github.com/eclipse-che/che-operator/pkg/common/chetypes"
	"github.com/eclipse-che/che-operator/pkg/provision/clientwrapper"
	"github.com/eclipse-che/che-operator/pkg/provision/syncher"
	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	routev1 "github.com/openshift/api/route/v1"
)

var Route = &routeHandler{
	suppressDiff:       false,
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
	opts := &clientwrapper.SyncOptions{
		MergeAnnotations:   false,
		MergeLabels:        false,
		PreserveFinalizers: true,
		SuppressDiff:       h.suppressDiff,
		DiffOpts: cmp.Options{
			h.diff,
			syncher.CmpMetadata(
				slices.Collect(maps.Keys(route.GetLabels())),
				slices.Collect(maps.Keys(route.GetAnnotations())),
				true,
				true,
			),
		},
	}

	return syncher.SyncWithOpts(
		cheCtx,
		route,
		opts,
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

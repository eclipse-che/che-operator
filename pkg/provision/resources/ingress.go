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
	networking "k8s.io/api/networking/v1"
)

var Ingress = &ingressHandler{
	suppressDiff:       false,
	allowForceRecreate: true,
	diff: cmp.Options{
		cmpopts.IgnoreFields(networking.Ingress{}, "TypeMeta", "Status"),
	},
}

type ingressHandler struct {
	suppressDiff       bool
	allowForceRecreate bool
	diff               cmp.Options
}

func (h *ingressHandler) Sync(cheCtx *chetypes.CheContext, ingress *networking.Ingress) error {
	opts := &clientwrapper.SyncOptions{
		MergeAnnotations:   false,
		MergeLabels:        false,
		PreserveFinalizers: true,
		SuppressDiff:       h.suppressDiff,
		DiffOpts: cmp.Options{
			h.diff,
			syncher.CmpMetadata(
				slices.Collect(maps.Keys(ingress.GetLabels())),
				slices.Collect(maps.Keys(ingress.GetAnnotations())),
				true,
				true,
			),
		},
	}

	return syncher.SyncWithOpts(
		cheCtx,
		ingress,
		opts,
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

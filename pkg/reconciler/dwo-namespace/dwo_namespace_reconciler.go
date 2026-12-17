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

package dwonamespace

import (
	"errors"
	"fmt"
	"time"

	"github.com/eclipse-che/che-operator/pkg/common/cheerrors"
	"github.com/eclipse-che/che-operator/pkg/common/chetypes"
	"github.com/eclipse-che/che-operator/pkg/common/dwo"
	"github.com/eclipse-che/che-operator/pkg/reconciler"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
)

type DWONamespaceReconciler struct {
	reconciler.Reconcilable
}

func NewReconciler() *DWONamespaceReconciler {
	return &DWONamespaceReconciler{}
}

func (c *DWONamespaceReconciler) Reconcile(cheCtx *chetypes.CheContext) (reconcile.Result, bool, error) {
	if err := c.discoverOperatorNamespace(cheCtx); err != nil {
		return reconcile.Result{},
			false,
			fmt.Errorf("failed to reconcile DevWorkspace Operator namespace: %w", err)
	}

	return reconcile.Result{}, true, nil
}

func (c *DWONamespaceReconciler) Finalize(_ *chetypes.CheContext) error {
	return nil
}

func (c *DWONamespaceReconciler) discoverOperatorNamespace(cheCtx *chetypes.CheContext) error {
	namespace, err := dwo.GetOperatorNamespace(cheCtx.Context, cheCtx.ClusterAPI.ClientWrapper)
	if err != nil {
		if errors.Is(err, dwo.ErrMultipleOperatorNamespaces) {
			return &cheerrors.RetryError{
				Err:          err,
				Message:      "Failed to determine the DevWorkspace Operator namespace",
				RequeueAfter: 30 * time.Second,
			}
		}

		return err
	}

	if namespace == "" {
		return &cheerrors.NotReadyError{
			Message:      "DevWorkspace Operator is not installed yet, waiting for it to be installed",
			RequeueAfter: 30 * time.Second,
		}
	}

	cheCtx.DWONamespace = namespace
	return nil
}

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
	"fmt"
	"time"

	"github.com/eclipse-che/che-operator/pkg/common/cheerrors"
	"github.com/eclipse-che/che-operator/pkg/common/chetypes"
	"github.com/eclipse-che/che-operator/pkg/common/dwo"
	"github.com/eclipse-che/che-operator/pkg/reconciler"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
)

type DevWorkspaceNamespaceReconciler struct {
	reconciler.Reconcilable
}

func NewReconciler() *DevWorkspaceNamespaceReconciler {
	return &DevWorkspaceNamespaceReconciler{}
}

func (c *DevWorkspaceNamespaceReconciler) Reconcile(cheCtx *chetypes.CheContext) (reconcile.Result, bool, error) {
	if err := c.discover(cheCtx); err != nil {
		return reconcile.Result{},
			false,
			fmt.Errorf("failed to reconcile DevWorkspaceOperator namespace: %w", err)
	}

	return reconcile.Result{}, true, nil
}

func (c *DevWorkspaceNamespaceReconciler) Finalize(_ *chetypes.CheContext) error {
	return nil
}

func (c *DevWorkspaceNamespaceReconciler) discover(cheCtx *chetypes.CheContext) error {
	namespace, err := dwo.GetOperatorNamespace(cheCtx.Context, cheCtx.ClusterAPI.ClientWrapper)
	if err != nil {
		return err
	}

	if namespace == "" {
		return &cheerrors.RetryError{
			Err:          fmt.Errorf("DevWorkspaceOperator not found"),
			Message:      "DevWorkspace Operator is not installed yet, waiting for it to be installed",
			RequeueAfter: 10 * time.Second,
		}
	}

	cheCtx.DWONamespace = namespace
	return nil
}

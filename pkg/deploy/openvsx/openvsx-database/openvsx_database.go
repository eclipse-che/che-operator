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

package openvsx_database

import (
	"context"
	"fmt"

	"github.com/eclipse-che/che-operator/pkg/common/chetypes"
	"github.com/eclipse-che/che-operator/pkg/common/constants"
	"github.com/eclipse-che/che-operator/pkg/reconciler"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"

	"sigs.k8s.io/controller-runtime/pkg/reconcile"
)

type OpenVSXDatabaseReconciler struct {
	reconciler.Reconcilable
}

var logger = ctrl.Log.WithName(constants.OpenVSXDatabaseComponentName)

func NewOpenVSXDatabaseReconciler() *OpenVSXDatabaseReconciler {
	return &OpenVSXDatabaseReconciler{}
}

func (p *OpenVSXDatabaseReconciler) Reconcile(cheCtx *chetypes.CheContext) (reconcile.Result, bool, error) {
	if !cheCtx.CheCluster.IsInternalOpenVSXRegistryEnabled() {
		p.deleteResources(cheCtx)
		return reconcile.Result{}, true, nil
	}

	err := p.syncService(cheCtx)
	if err != nil {
		return reconcile.Result{}, false, fmt.Errorf("failed to sync service: %w", err)
	}

	err = p.syncPVC(cheCtx)
	if err != nil {
		return reconcile.Result{}, false, fmt.Errorf("failed to sync pvc: %w", err)
	}

	done, err := p.syncDeployment(cheCtx)
	if !done {
		if err != nil {
			err = fmt.Errorf("failed to sync deployment: %w", err)
		}
		return reconcile.Result{}, false, err
	}

	return reconcile.Result{}, true, nil
}

func (p *OpenVSXDatabaseReconciler) Finalize(_ *chetypes.CheContext) error {
	return nil
}

func (p *OpenVSXDatabaseReconciler) deleteResources(cheCtx *chetypes.CheContext) {
	objtKey := types.NamespacedName{
		Name:      constants.OpenVSXDatabaseComponentName,
		Namespace: cheCtx.CheCluster.Namespace,
	}
	cw := cheCtx.ClusterAPI.ClientWrapper

	err := cw.DeleteByKeyIgnoreNotFound(context.TODO(), objtKey, &appsv1.Deployment{})
	if err != nil {
		logger.Error(err, "Failed to delete Deployment", "Name", objtKey.Name)
	}

	err = cw.DeleteByKeyIgnoreNotFound(context.TODO(), objtKey, &corev1.Service{})
	if err != nil {
		logger.Error(err, "Failed to delete Service", "Name", objtKey.Name)
	}

	err = cw.DeleteByKeyIgnoreNotFound(context.TODO(), objtKey, &corev1.PersistentVolumeClaim{})
	if err != nil {
		logger.Error(err, "Failed to delete PVC", "Name", objtKey.Name)
	}
}

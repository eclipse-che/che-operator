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

package openvsxdatabase

import (
	"fmt"

	"github.com/eclipse-che/che-operator/pkg/common/chelabels"
	"github.com/eclipse-che/che-operator/pkg/common/chetypes"
	"github.com/eclipse-che/che-operator/pkg/provision/resources"
	"github.com/eclipse-che/che-operator/pkg/reconciler"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
)

const (
	ComponentName = "openvsx-database"

	ServicePort = int32(5432)

	memoryLimit   = "1024Mi"
	memoryRequest = "256Mi"
	cpuLimit      = "1"
	cpuRequest    = "100m"
	pvcClaimSize  = "1Gi"
)

type OpenVSXDatabaseReconciler struct {
	reconciler.Reconcilable
}

func NewReconciler() *OpenVSXDatabaseReconciler {
	return &OpenVSXDatabaseReconciler{}
}

func (r *OpenVSXDatabaseReconciler) Reconcile(cheCtx *chetypes.CheContext) (reconcile.Result, bool, error) {
	if cheCtx.CheCluster.IsInternalOpenVSXRegistryEnabled() {
		if err := r.syncAll(cheCtx); err != nil {
			return reconcile.Result{},
				false,
				fmt.Errorf("failed to reconcile OpenVSX database: %w", err)
		}

		return reconcile.Result{}, true, nil
	}

	err := r.deleteAll(cheCtx)
	return reconcile.Result{}, err == nil, err
}

func (r *OpenVSXDatabaseReconciler) syncAll(cheCtx *chetypes.CheContext) error {
	if err := r.syncService(cheCtx); err != nil {
		return err
	}

	if err := r.syncPVC(cheCtx); err != nil {
		return err
	}

	if err := r.syncDeployment(cheCtx); err != nil {
		return err
	}

	return nil
}

func (r *OpenVSXDatabaseReconciler) syncService(cheCtx *chetypes.CheContext) error {
	labels := chelabels.GetStandardLabels(ComponentName)

	service := &corev1.Service{
		TypeMeta: metav1.TypeMeta{
			Kind:       "Service",
			APIVersion: "v1",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:      ComponentName,
			Namespace: cheCtx.CheCluster.Namespace,
			Labels:    labels,
		},
		Spec: corev1.ServiceSpec{
			Ports: []corev1.ServicePort{
				{
					Name:       ComponentName,
					Port:       ServicePort,
					TargetPort: intstr.FromInt32(ServicePort),
					Protocol:   corev1.ProtocolTCP,
				},
			},
			Selector: labels,
		},
	}

	return resources.Service.Sync(cheCtx, service)
}

func (r *OpenVSXDatabaseReconciler) syncPVC(cheCtx *chetypes.CheContext) error {
	claimSize := pvcClaimSize

	if cheCtx.CheCluster.Spec.Components.OpenVSXRegistry.Database != nil &&
		cheCtx.CheCluster.Spec.Components.OpenVSXRegistry.Database.Storage != nil &&
		cheCtx.CheCluster.Spec.Components.OpenVSXRegistry.Database.Storage.ClaimSize != "" {

		claimSize = cheCtx.CheCluster.Spec.Components.OpenVSXRegistry.Database.Storage.ClaimSize
	}

	pvc := &corev1.PersistentVolumeClaim{}
	exists, err := resources.PVC.Get(cheCtx, ComponentName, cheCtx.CheCluster.Namespace, pvc)
	if err != nil {
		return err
	}
	if exists {
		pvc.Spec.Resources.Requests[corev1.ResourceStorage] = resource.MustParse(claimSize)
		return resources.PVC.Sync(cheCtx, pvc)
	}

	pvc = &corev1.PersistentVolumeClaim{
		TypeMeta: metav1.TypeMeta{
			Kind:       "PersistentVolumeClaim",
			APIVersion: "v1",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:      ComponentName,
			Namespace: cheCtx.CheCluster.Namespace,
			Labels:    chelabels.GetStandardLabels(ComponentName),
		},
		Spec: corev1.PersistentVolumeClaimSpec{
			AccessModes: []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce},
			Resources: corev1.VolumeResourceRequirements{
				Requests: corev1.ResourceList{
					corev1.ResourceStorage: resource.MustParse(claimSize),
				},
			},
		},
	}

	return client.IgnoreAlreadyExists(resources.PVC.Create(cheCtx, pvc))
}

func (r *OpenVSXDatabaseReconciler) Finalize(_ *chetypes.CheContext) error {
	return nil
}

func (r *OpenVSXDatabaseReconciler) deleteAll(cheCtx *chetypes.CheContext) error {
	if err := resources.Deployment.Delete(cheCtx, ComponentName, cheCtx.CheCluster.Namespace); err != nil {
		return err
	}

	if err := resources.Service.Delete(cheCtx, ComponentName, cheCtx.CheCluster.Namespace); err != nil {
		return err
	}

	if err := resources.PVC.Delete(cheCtx, ComponentName, cheCtx.CheCluster.Namespace); err != nil {
		return err
	}

	return nil
}

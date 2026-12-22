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

package pluginregistry

import (
	"fmt"
	"strconv"

	"github.com/eclipse-che/che-operator/pkg/common/chelabels"
	"github.com/eclipse-che/che-operator/pkg/reconciler"
	"k8s.io/apimachinery/pkg/util/intstr"

	"github.com/eclipse-che/che-operator/pkg/provision/resources"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	corev1 "k8s.io/api/core/v1"

	"github.com/eclipse-che/che-operator/pkg/common/chetypes"
	"github.com/eclipse-che/che-operator/pkg/deploy/gateway"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
)

const (
	componentName = "plugin-registry"
)

type PluginRegistryReconciler struct {
	reconciler.Reconcilable
}

func NewReconciler() *PluginRegistryReconciler {
	return &PluginRegistryReconciler{}
}

func (r *PluginRegistryReconciler) Reconcile(cheCtx *chetypes.CheContext) (reconcile.Result, bool, error) {
	if cheCtx.CheCluster.IsInternalPluginRegistryDisabled() {
		err := r.deleteAll(cheCtx)
		return reconcile.Result{}, err == nil, err
	}

	if err := r.syncAll(cheCtx); err != nil {
		return reconcile.Result{},
			false,
			fmt.Errorf("failed to reconcile Plugin Registry: %w", err)
	}

	return reconcile.Result{}, true, nil
}

func (r *PluginRegistryReconciler) Finalize(_ *chetypes.CheContext) error {
	return nil
}

func (r *PluginRegistryReconciler) syncAll(cheCtx *chetypes.CheContext) error {
	if err := r.syncService(cheCtx); err != nil {
		return err
	}

	if err := r.syncGatewayConfig(cheCtx); err != nil {
		return err
	}

	if err := r.syncConfigMap(cheCtx); err != nil {
		return err
	}

	if err := r.syncDeployment(cheCtx); err != nil {
		return err
	}

	if err := r.syncStatus(cheCtx); err != nil {
		return err
	}

	return nil
}

func (r *PluginRegistryReconciler) deleteAll(cheCtx *chetypes.CheContext) error {
	cheCtx.CheCluster.Status.PluginRegistryURL = ""
	if err := resources.CheCluster.SyncStatus(cheCtx); err != nil {
		return err
	}

	if err := resources.Deployment.Delete(cheCtx, componentName, cheCtx.CheCluster.Namespace); err != nil {
		return err
	}

	if err := resources.ConfigMap.Delete(cheCtx, componentName, cheCtx.CheCluster.Namespace); err != nil {
		return err
	}

	if err := resources.ConfigMap.Delete(cheCtx, gateway.GetConfigmapName(componentName), cheCtx.CheCluster.Namespace); err != nil {
		return err
	}

	if err := resources.Service.Delete(cheCtx, componentName, cheCtx.CheCluster.Namespace); err != nil {
		return err
	}

	return nil
}

func (r *PluginRegistryReconciler) syncService(cheCtx *chetypes.CheContext) error {
	labels := chelabels.GetStandardLabels(componentName)

	service := &corev1.Service{
		TypeMeta: metav1.TypeMeta{
			Kind:       "Service",
			APIVersion: "v1",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:      componentName,
			Namespace: cheCtx.CheCluster.Namespace,
			Labels:    labels,
		},
		Spec: corev1.ServiceSpec{
			Ports: []corev1.ServicePort{
				{
					Name:       "http",
					Port:       8080,
					TargetPort: intstr.FromInt32(8080),
					Protocol:   "TCP",
				},
			},
			Selector: labels,
		},
	}

	return resources.Service.Sync(cheCtx, service)
}

func (r *PluginRegistryReconciler) syncGatewayConfig(cheCtx *chetypes.CheContext) error {
	cfg := r.createGatewayConfig()

	cm, err := gateway.GetConfigmapForGatewayConfig(cheCtx, componentName, cfg)
	if err != nil {
		return err
	}

	return resources.ConfigMap.Sync(cheCtx, cm)
}

func (r *PluginRegistryReconciler) createGatewayConfig() *gateway.TraefikConfig {
	pathPrefix := "/" + componentName
	rule := fmt.Sprintf("PathPrefix(`%s`)", pathPrefix)
	serviceAddr := fmt.Sprintf("http://%s:8080", componentName)

	return gateway.CreateCommonTraefikConfig(componentName, rule, 10, serviceAddr, []string{pathPrefix})
}

func (r *PluginRegistryReconciler) syncConfigMap(cheCtx *chetypes.CheContext) error {
	cm := &corev1.ConfigMap{
		TypeMeta: metav1.TypeMeta{
			Kind:       "ConfigMap",
			APIVersion: "v1",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:      componentName,
			Namespace: cheCtx.CheCluster.Namespace,
			Labels:    chelabels.GetStandardLabels(componentName),
		},
		Data: map[string]string{
			"CHE_SIDECAR_CONTAINERS_REGISTRY_URL":          cheCtx.CheCluster.Spec.ContainerRegistry.Hostname,
			"CHE_SIDECAR_CONTAINERS_REGISTRY_ORGANIZATION": cheCtx.CheCluster.Spec.ContainerRegistry.Organization,
			"CHE_PLUGIN_REGISTRY_URL":                      r.getPluginRegistryUrl(cheCtx),
			"CHE_PLUGIN_REGISTRY_INTERNAL_URL":             fmt.Sprintf("http://%s.%s.svc:8080", componentName, cheCtx.CheCluster.Namespace),
			"START_OPENVSX":                                strconv.FormatBool(cheCtx.CheCluster.IsInternalPluginRegistryWithOpenVSXEnabled()),
		},
	}

	return resources.ConfigMap.Sync(cheCtx, cm)
}

func (r *PluginRegistryReconciler) syncStatus(cheCtx *chetypes.CheContext) error {
	cheCtx.CheCluster.Status.PluginRegistryURL = r.getPluginRegistryUrl(cheCtx)
	return resources.CheCluster.SyncStatus(cheCtx)
}

func (r *PluginRegistryReconciler) syncDeployment(cheCtx *chetypes.CheContext) error {
	deployment, err := r.buildDeployment(cheCtx)
	if err != nil {
		return err
	}

	return resources.Deployment.Sync(cheCtx, deployment)
}

func (r *PluginRegistryReconciler) getPluginRegistryUrl(cheCtx *chetypes.CheContext) string {
	return fmt.Sprintf("https://%s/%s/v3", cheCtx.CheHost, componentName)
}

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

package monitoring

import (
	"fmt"
	"os"

	"github.com/eclipse-che/che-operator/pkg/common/infrastructure"
	defaults "github.com/eclipse-che/che-operator/pkg/common/operator-defaults"
	"github.com/eclipse-che/che-operator/pkg/common/utils"
	"github.com/eclipse-che/che-operator/pkg/provision/clientwrapper"
	"github.com/eclipse-che/che-operator/pkg/provision/resources"
	"github.com/eclipse-che/che-operator/pkg/reconciler"
	rbacv1 "k8s.io/api/rbac/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/eclipse-che/che-operator/pkg/common/chetypes"
	monitoringv1 "github.com/prometheus-operator/prometheus-operator/pkg/apis/monitoring/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
)

const (
	componentName            = "metrics"
	metricsPortName          = "metrics"
	openshiftMonitoringLabel = "openshift.io/cluster-monitoring"

	prometheusServiceAccount     = "prometheus-k8s"
	openShiftMonitoringNamespace = "openshift-monitoring"

	defaultMetricsUpdateInterval monitoringv1.Duration = "10s"
)

type MonitoringResourceProvider interface {
	BuildPrometheusRole(*chetypes.CheContext) (*rbacv1.Role, error)
	BuildPrometheusRoleBinding(*chetypes.CheContext) (*rbacv1.RoleBinding, error)
	BuildServiceMonitor(*chetypes.CheContext) (*monitoringv1.ServiceMonitor, error)
}

type MetricsReconciler struct {
	reconciler.Reconcilable

	isAbandonedResourcesDeleted bool
}

func NewMetricsReconciler() *MetricsReconciler {
	return &MetricsReconciler{}
}

func (r *MetricsReconciler) Reconcile(cheCtx *chetypes.CheContext) (reconcile.Result, bool, error) {
	if err := r.syncAll(cheCtx); err != nil {
		return reconcile.Result{},
			false,
			fmt.Errorf("failed to reconcile monitoring resources: %w", err)
	}

	return reconcile.Result{}, true, nil
}

func (r *MetricsReconciler) syncAll(cheCtx *chetypes.CheContext) error {
	if err := r.syncMonitoringResources(cheCtx, &DWOMonitoringResourceProvider{}); err != nil {
		return err
	}

	if infrastructure.IsOpenShift() {
		if err := r.addOpenShiftMonitoringLabel(cheCtx); err != nil {
			return err
		}
	}

	isCheServerMetricsEnabled := cheCtx.CheCluster.Spec.Components.Metrics.Enable
	if isCheServerMetricsEnabled {
		if err := r.syncMonitoringResources(cheCtx, &CheServerMonitoringResourceProvider{}); err != nil {
			return err
		}
	} else {
		if err := r.deleteMonitoringResources(cheCtx, &CheServerMonitoringResourceProvider{}); err != nil {
			return err
		}
	}

	// It is safe to remove abandoned resources after reconciling new ones
	// since resources names are different.
	if !r.isAbandonedResourcesDeleted {
		if err := r.deleteLegacyResources(cheCtx); err != nil {
			return err
		}

		// We don't need to delete them on every reconcile loop even
		// having the fact they can be recreated by external tools.
		r.isAbandonedResourcesDeleted = true
	}

	return nil
}

func (r *MetricsReconciler) Finalize(cheCtx *chetypes.CheContext) error {
	return r.deleteAll(cheCtx)
}

func (r *MetricsReconciler) deleteAll(cheCtx *chetypes.CheContext) error {
	// Do not remove the openshift.io/cluster-monitoring label,
	// as it may have already existed.

	if err := r.deleteMonitoringResources(cheCtx, &CheServerMonitoringResourceProvider{}); err != nil {
		return err
	}

	if err := r.deleteMonitoringResources(cheCtx, &DWOMonitoringResourceProvider{}); err != nil {
		return err
	}

	return nil
}

func (r *MetricsReconciler) syncMonitoringResources(cheCtx *chetypes.CheContext, mrp MonitoringResourceProvider) error {
	role, err := mrp.BuildPrometheusRole(cheCtx)
	if err != nil {
		return err
	}
	if err := resources.Role.Sync(cheCtx, role); err != nil {
		return err
	}

	roleBinding, err := mrp.BuildPrometheusRoleBinding(cheCtx)
	if err != nil {
		return err
	}
	if err := resources.RoleBinding.Sync(cheCtx, roleBinding); err != nil {
		return err
	}

	serviceMonitor, err := mrp.BuildServiceMonitor(cheCtx)
	if err != nil {
		return err
	}
	if err := resources.ServiceMonitor.Sync(cheCtx, serviceMonitor); err != nil {
		return err
	}

	return nil
}

func (r *MetricsReconciler) deleteMonitoringResources(cheCtx *chetypes.CheContext, mrp MonitoringResourceProvider) error {
	serviceMonitor, err := mrp.BuildServiceMonitor(cheCtx)
	if err != nil {
		return err
	}
	if err := resources.ServiceMonitor.Delete(cheCtx, serviceMonitor.Name, serviceMonitor.Namespace); err != nil {
		return err
	}

	roleBinding, err := mrp.BuildPrometheusRoleBinding(cheCtx)
	if err != nil {
		return err
	}
	if err := resources.RoleBinding.Delete(cheCtx, roleBinding.Name, roleBinding.Namespace); err != nil {
		return err
	}

	role, err := mrp.BuildPrometheusRole(cheCtx)
	if err != nil {
		return err
	}
	if err := resources.Role.Delete(cheCtx, role.Name, role.Namespace); err != nil {
		return err
	}

	return nil
}

func (r *MetricsReconciler) addOpenShiftMonitoringLabel(cheCtx *chetypes.CheContext) error {
	cw := cheCtx.ClusterAPI.NonCachingClientWrapper

	namespace := &corev1.Namespace{}
	exists, err := cw.GetIgnoreNotFound(cheCtx.Context, types.NamespacedName{Name: cheCtx.CheCluster.Namespace}, namespace)
	if err != nil {
		return fmt.Errorf("failed to get namespace %s: %w", cheCtx.CheCluster.Namespace, err)
	}
	if !exists {
		return fmt.Errorf("namespace %s not found", cheCtx.CheCluster.Namespace)
	}

	if namespace.Labels[openshiftMonitoringLabel] == "true" {
		return nil
	}

	patch := []byte(fmt.Sprintf(`{"metadata":{"labels":{"%s":"true"}}}`, openshiftMonitoringLabel))
	err = cw.Patch(cheCtx.Context, namespace, client.RawPatch(types.MergePatchType, patch))
	if err != nil {
		return fmt.Errorf("failed to patch namespace %s: %w", cheCtx.CheCluster.Namespace, err)
	}

	return nil
}

// Deletes legacy resources, that previously were mentioned in the documentation.
func (r *MetricsReconciler) deleteLegacyResources(cheCtx *chetypes.CheContext) error {
	operatorNamespace, err := infrastructure.GetOperatorNamespace()
	if err != nil {
		return err
	}

	objects := []client.Object{
		&monitoringv1.ServiceMonitor{ObjectMeta: metav1.ObjectMeta{Name: "che-host", Namespace: cheCtx.CheCluster.Namespace}},
		&monitoringv1.ServiceMonitor{ObjectMeta: metav1.ObjectMeta{Name: "devworkspace-controller", Namespace: cheCtx.CheCluster.Namespace}},
		&monitoringv1.ServiceMonitor{ObjectMeta: metav1.ObjectMeta{Name: "openshift-devspaces-metrics-exporter", Namespace: operatorNamespace}},
		&rbacv1.Role{ObjectMeta: metav1.ObjectMeta{Name: "prometheus-k8s", Namespace: cheCtx.CheCluster.Namespace}},
		&rbacv1.Role{ObjectMeta: metav1.ObjectMeta{Name: "prometheus-k8s", Namespace: operatorNamespace}},
		&rbacv1.RoleBinding{ObjectMeta: metav1.ObjectMeta{Name: fmt.Sprintf("view-%s-openshift-monitoring-prometheus-k8s", defaults.GetCheFlavor()), Namespace: cheCtx.CheCluster.Namespace}},
		&rbacv1.RoleBinding{ObjectMeta: metav1.ObjectMeta{Name: fmt.Sprintf("view-%s-openshift-monitoring-prometheus-k8s", defaults.GetCheFlavor()), Namespace: operatorNamespace}},
		&rbacv1.RoleBinding{ObjectMeta: metav1.ObjectMeta{Name: "view-openshift-monitoring-prometheus-k8s", Namespace: operatorNamespace}},
	}

	for _, obj := range objects {
		key := client.ObjectKeyFromObject(obj)

		err := cheCtx.ClusterAPI.NonCachingClientWrapper.DeleteByKeyIgnoreNotFound(cheCtx.Context, key, obj)
		if err != nil {
			return fmt.Errorf("failed to delete %s %s: %w", clientwrapper.GetObjectType(obj), key, err)
		}
	}

	return nil
}

func getServiceMonitorInterval(cheCtx *chetypes.CheContext, name, namespace string) (monitoringv1.Duration, error) {
	serviceMonitor := &monitoringv1.ServiceMonitor{}
	exists, err := resources.ServiceMonitor.Get(cheCtx, name, namespace, serviceMonitor)
	if err != nil {
		return "", err
	}

	if exists && len(serviceMonitor.Spec.Endpoints) == 1 && serviceMonitor.Spec.Endpoints[0].Interval != "" {
		return serviceMonitor.Spec.Endpoints[0].Interval, nil
	}

	return defaultMetricsUpdateInterval, nil
}

func getOpenShiftMonitoringNamespace() string {
	return utils.ValueOrDef(os.Getenv("CHE_OPERATOR__OPENSHIFT_MONITORING_NAMESPACE"), openShiftMonitoringNamespace)
}

func getPrometheusServiceAccount() string {
	return utils.ValueOrDef(os.Getenv("CHE_OPERATOR__PROMETHEUS_SERVICE_ACCOUNT"), prometheusServiceAccount)
}

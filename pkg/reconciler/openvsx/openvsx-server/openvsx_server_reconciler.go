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

package openvsxserver

import (
	_ "embed"
	"fmt"

	"github.com/eclipse-che/che-operator/pkg/common/chelabels"
	"github.com/eclipse-che/che-operator/pkg/common/cheproxy"
	"github.com/eclipse-che/che-operator/pkg/common/chetypes"
	"github.com/eclipse-che/che-operator/pkg/common/constants"
	"github.com/eclipse-che/che-operator/pkg/common/utils"
	"github.com/eclipse-che/che-operator/pkg/deploy"
	"github.com/eclipse-che/che-operator/pkg/deploy/gateway"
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
	serverComponentName = "openvsx-server"
	pathPrefix          = "openvsx"

	servicePort = int32(8080)

	serverMemoryLimit   = "4Gi"
	serverMemoryRequest = "1Gi"
	serverCpuLimit      = "1"
	serverCpuRequest    = "100m"
	pvcClaimSize        = "3Gi"

	jobMemoryLimit   = "1Gi"
	jobMemoryRequest = "256Mi"
	jobCpuLimit      = "500m"
	jobCpuRequest    = "100m"

	publisherExtensionsComponentName = "openvsx-server-publisher"
	publisherExtensionsConfigMapName = "openvsx-server-extensions"

	extensionAutoUpdaterComponentName = "openvsx-server-extensions-update"
	extensionAutoUpdaterSchedule      = "0 0 * * 0"

	databaseProvisionerComponentName = "openvsx-database-provision"
)

type OpenVSXServerReconciler struct {
	reconciler.Reconcilable

	// extensionsVersion tracks the last synced ConfigMap version to avoid unnecessary Job churn.
	// Resets on operator restart, which is safe - the Job is idempotent.
	extensionsVersion string
	// extensionsProxyFingerprint tracks the last proxy settings applied to the publisher Job
	// so proxy-only changes recreate the Job without requiring a ConfigMap edit.
	extensionsProxyFingerprint string
	// databaseProvisioned prevents recreating the database provision Job on every reconcile.
	// Resets on operator restart, which is safe - the Job uses ON CONFLICT DO NOTHING.
	databaseProvisioned bool
}

var (
	//go:embed application.yml
	applicationConfig string
)

func NewReconciler() *OpenVSXServerReconciler {
	return &OpenVSXServerReconciler{
		extensionsVersion:          "",
		extensionsProxyFingerprint: "",
	}
}

func (r *OpenVSXServerReconciler) Reconcile(cheCtx *chetypes.CheContext) (reconcile.Result, bool, error) {
	if cheCtx.CheCluster.IsInternalOpenVSXRegistryEnabled() {
		if err := r.syncAll(cheCtx); err != nil {
			return reconcile.Result{},
				false,
				fmt.Errorf("failed to reconcile OpenVSX server: %w", err)
		}

		return reconcile.Result{}, true, nil
	}

	err := r.deleteAll(cheCtx)

	r.extensionsVersion = ""
	r.extensionsProxyFingerprint = ""
	r.databaseProvisioned = false

	return reconcile.Result{}, err == nil, err
}

func (r *OpenVSXServerReconciler) syncAll(cheCtx *chetypes.CheContext) error {
	if err := r.syncConfigMap(cheCtx); err != nil {
		return err
	}

	if err := r.syncPVC(cheCtx); err != nil {
		return err
	}

	if err := r.syncDeployment(cheCtx); err != nil {
		return err
	}

	if err := r.syncService(cheCtx); err != nil {
		return err
	}

	if err := r.syncGatewayConfig(cheCtx); err != nil {
		return err
	}

	if err := r.syncStatus(cheCtx); err != nil {
		return err
	}

	if err := r.syncDefaultExtensionsConfig(cheCtx); err != nil {
		return err
	}

	if cheCtx.CheCluster.IsExtensionAutoUpdaterEnabled() {
		if err := r.syncExtensionUpdaterCronJob(cheCtx); err != nil {
			return err
		}
	} else {
		if err := r.deleteExtensionUpdaterCronJob(cheCtx); err != nil {
			return err
		}
	}

	// Seeding the users and their tokens has to wait for openvsx-server: it applies the
	// Flyway migrations on startup, and writing to a schema that is still being migrated
	// fails. The publisher Job below authenticates with the token this Job inserts.
	if !r.databaseProvisioned {
		if err := r.syncDatabaseProvisioner(cheCtx); err != nil {
			return err
		}

		r.databaseProvisioned = true
	}

	extensionsVersion, err := r.getExtensionsVersion(cheCtx)
	if err != nil {
		return err
	}
	proxyFingerprint := getProxyFingerprint(cheCtx.Proxy)
	if extensionsVersion != r.extensionsVersion || proxyFingerprint != r.extensionsProxyFingerprint {
		if err = r.syncExtensions(cheCtx); err != nil {
			return err
		}

		r.extensionsVersion = extensionsVersion
		r.extensionsProxyFingerprint = proxyFingerprint
	}

	return nil
}

func (r *OpenVSXServerReconciler) syncConfigMap(cheCtx *chetypes.CheContext) error {
	cm := &corev1.ConfigMap{}
	exists, err := resources.ConfigMap.Get(cheCtx, serverComponentName, cheCtx.CheCluster.Namespace, cm)
	if err != nil {
		return err
	}
	if exists {
		cm.Annotations = utils.NonNilMap(cm.Annotations)
		cm.Annotations[constants.CheLastAppliedConfiguration] = applicationConfig
		return resources.ConfigMap.Sync(cheCtx, cm)
	}

	cm = &corev1.ConfigMap{
		TypeMeta: metav1.TypeMeta{
			Kind:       "ConfigMap",
			APIVersion: "v1",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:      serverComponentName,
			Namespace: cheCtx.CheCluster.Namespace,
			Labels:    chelabels.GetStandardLabels(serverComponentName),
			Annotations: map[string]string{
				constants.CheLastAppliedConfiguration: applicationConfig,
			},
		},
		Data: map[string]string{
			"application.yml": applicationConfig,
		},
	}

	return client.IgnoreAlreadyExists(resources.ConfigMap.Create(cheCtx, cm))
}

func (r *OpenVSXServerReconciler) syncPVC(cheCtx *chetypes.CheContext) error {
	claimSize := pvcClaimSize

	if cheCtx.CheCluster.Spec.Components.OpenVSXRegistry.Server != nil &&
		cheCtx.CheCluster.Spec.Components.OpenVSXRegistry.Server.Storage != nil &&
		cheCtx.CheCluster.Spec.Components.OpenVSXRegistry.Server.Storage.ClaimSize != "" {

		claimSize = cheCtx.CheCluster.Spec.Components.OpenVSXRegistry.Server.Storage.ClaimSize
	}

	pvc := &corev1.PersistentVolumeClaim{}
	exists, err := resources.PVC.Get(cheCtx, serverComponentName, cheCtx.CheCluster.Namespace, pvc)
	if err != nil {
		return fmt.Errorf("failed to get PVC: %w", err)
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
			Name:      serverComponentName,
			Namespace: cheCtx.CheCluster.Namespace,
			Labels:    deploy.GetLabels(serverComponentName),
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

func (r *OpenVSXServerReconciler) syncService(cheCtx *chetypes.CheContext) error {
	labels := chelabels.GetStandardLabels(serverComponentName)

	service := &corev1.Service{
		TypeMeta: metav1.TypeMeta{
			Kind:       "Service",
			APIVersion: "v1",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:      serverComponentName,
			Namespace: cheCtx.CheCluster.Namespace,
			Labels:    labels,
		},
		Spec: corev1.ServiceSpec{
			Ports: []corev1.ServicePort{
				{
					Name:       serverComponentName,
					Port:       servicePort,
					TargetPort: intstr.FromInt32(servicePort),
					Protocol:   corev1.ProtocolTCP,
				},
			},
			Selector: labels,
		},
	}

	return resources.Service.Sync(cheCtx, service)
}

func (r *OpenVSXServerReconciler) syncGatewayConfig(cheCtx *chetypes.CheContext) error {
	rule := fmt.Sprintf("PathPrefix(`%s`)", "/"+pathPrefix)
	serviceAddr := fmt.Sprintf("http://%s:8080", serverComponentName)

	cfg := gateway.CreateCommonTraefikConfig(serverComponentName, rule, 10, serviceAddr, []string{})

	cm, err := gateway.GetConfigmapForGatewayConfig(cheCtx, serverComponentName, cfg)
	if err != nil {
		return err
	}

	return resources.ConfigMap.Sync(cheCtx, cm)
}

func (r *OpenVSXServerReconciler) syncStatus(cheCtx *chetypes.CheContext) error {
	cheCtx.CheCluster.Status.OpenVSXURL = getOpenVSXServerPublicURL(cheCtx)
	return resources.CheCluster.SyncStatus(cheCtx)
}

func (r *OpenVSXServerReconciler) deleteAll(cheCtx *chetypes.CheContext) error {
	if err := r.deleteExtensionUpdaterCronJob(cheCtx); err != nil {
		return err
	}

	if err := resources.Job.Delete(cheCtx, databaseProvisionerComponentName, cheCtx.CheCluster.Namespace); err != nil {
		return err
	}

	if err := resources.Job.Delete(cheCtx, publisherExtensionsComponentName, cheCtx.CheCluster.Namespace); err != nil {
		return err
	}

	if err := resources.Deployment.Delete(cheCtx, serverComponentName, cheCtx.CheCluster.Namespace); err != nil {
		return err
	}

	if err := resources.Service.Delete(cheCtx, serverComponentName, cheCtx.CheCluster.Namespace); err != nil {
		return err
	}

	gatewayConfigMapName := gateway.GetConfigmapName(serverComponentName)
	if err := resources.ConfigMap.Delete(cheCtx, gatewayConfigMapName, cheCtx.CheCluster.Namespace); err != nil {
		return err
	}

	if err := resources.ConfigMap.Delete(cheCtx, serverComponentName, cheCtx.CheCluster.Namespace); err != nil {
		return err
	}

	if err := resources.ConfigMap.Delete(cheCtx, publisherExtensionsConfigMapName, cheCtx.CheCluster.Namespace); err != nil {
		return err
	}

	if err := resources.PVC.Delete(cheCtx, serverComponentName, cheCtx.CheCluster.Namespace); err != nil {
		return err
	}

	cheCtx.CheCluster.Status.OpenVSXURL = ""
	if err := resources.CheCluster.SyncStatus(cheCtx); err != nil {
		return err
	}

	return nil
}

func (r *OpenVSXServerReconciler) deleteExtensionUpdaterCronJob(cheCtx *chetypes.CheContext) error {
	return resources.CronJob.Delete(cheCtx, extensionAutoUpdaterComponentName, cheCtx.CheCluster.Namespace)
}

func (r *OpenVSXServerReconciler) Finalize(_ *chetypes.CheContext) error {
	return nil
}

// getProxyFingerprint returns a stable string for the proxy settings injected into the publisher Job.
func getProxyFingerprint(proxy *cheproxy.Proxy) string {
	if proxy == nil {
		return ""
	}
	return fmt.Sprintf("%s|%s|%s", proxy.HttpProxy, proxy.HttpsProxy, proxy.NoProxy)
}

func getOpenVSXServerPublicURL(cheCtx *chetypes.CheContext) string {
	return fmt.Sprintf("https://%s/%s", cheCtx.CheHost, pathPrefix)
}

func getOpenVSXServiceURL(cheCtx *chetypes.CheContext) string {
	return fmt.Sprintf("http://%s.%s.svc:%d/%s", serverComponentName, cheCtx.CheCluster.Namespace, servicePort, pathPrefix)
}

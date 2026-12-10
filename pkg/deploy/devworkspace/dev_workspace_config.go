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

package devworkspace

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"time"

	controllerv1alpha1 "github.com/devfile/devworkspace-operator/apis/controller/v1alpha1"
	chev2 "github.com/eclipse-che/che-operator/api/v2"
	"github.com/eclipse-che/che-operator/pkg/common/chelabels"
	"github.com/eclipse-che/che-operator/pkg/common/chetypes"
	"github.com/eclipse-che/che-operator/pkg/common/constants"
	"github.com/eclipse-che/che-operator/pkg/common/diffs"
	defaults "github.com/eclipse-che/che-operator/pkg/common/operator-defaults"
	"github.com/eclipse-che/che-operator/pkg/common/utils"
	"github.com/eclipse-che/che-operator/pkg/deploy/tls"
	"github.com/eclipse-che/che-operator/pkg/provision/clientwrapper"
	"github.com/eclipse-che/che-operator/pkg/reconciler"
	v1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
)

const (
	devWorkspaceConfigName = "devworkspace-config"
)

type DevWorkspaceConfigReconciler struct {
	reconciler.Reconcilable
}

func NewDevWorkspaceConfigReconciler() *DevWorkspaceConfigReconciler {
	return &DevWorkspaceConfigReconciler{}
}

func (d *DevWorkspaceConfigReconciler) Reconcile(cheCtx *chetypes.CheContext) (reconcile.Result, bool, error) {
	if cheCtx.DWONamespace == "" {
		return reconcile.Result{RequeueAfter: time.Second}, false, fmt.Errorf("DevWorkspace Operator namespace is empty")
	}

	dwoc := &controllerv1alpha1.DevWorkspaceOperatorConfig{
		ObjectMeta: metav1.ObjectMeta{
			Name:      devWorkspaceConfigName,
			Namespace: cheCtx.CheCluster.Namespace,
		},
	}
	key := types.NamespacedName{Name: devWorkspaceConfigName, Namespace: cheCtx.CheCluster.Namespace}
	if _, err := cheCtx.ClusterAPI.ClientWrapper.GetIgnoreNotFound(cheCtx.Context, key, dwoc); err != nil {
		return reconcile.Result{}, false, err
	}

	// Ensure TypeMeta is set correctly
	dwoc.TypeMeta = metav1.TypeMeta{
		Kind:       "DevWorkspaceOperatorConfig",
		APIVersion: controllerv1alpha1.GroupVersion.String(),
	}

	if dwoc.Config == nil {
		dwoc.Config = &controllerv1alpha1.OperatorConfiguration{}
	}

	if err := updateWorkspaceConfig(cheCtx, dwoc.Config); err != nil {
		return reconcile.Result{}, false, err
	}

	if err := controllerutil.SetControllerReference(cheCtx.CheCluster, dwoc, cheCtx.ClusterAPI.Scheme); err != nil {
		return reconcile.Result{RequeueAfter: time.Second}, false, err
	}

	// Sync decodes the API server response back into dwoc, so take the copy
	// for the operator namespace before syncing.
	config := dwoc.Config.DeepCopy()

	if err := cheCtx.ClusterAPI.ClientWrapper.Sync(cheCtx.Context, dwoc); err != nil {
		return reconcile.Result{RequeueAfter: time.Second}, false, err
	}

	// Phase 1 of trusted DevWorkspaceOperatorConfig resolution: keep the Che-namespace
	// object (current DWO still reads the attribute namespace) and also write it into
	// the operator namespace, which is the only place a later DWO will look.
	// See devfile/devworkspace-operator adr/2026-12-02-trusted-devworkspace-config-resolution.md.
	if err := d.syncOperatorNamespaceConfig(cheCtx, config); err != nil {
		return reconcile.Result{RequeueAfter: time.Second}, false, err
	}

	return reconcile.Result{}, true, nil
}

func (d *DevWorkspaceConfigReconciler) Finalize(cheCtx *chetypes.CheContext) error {
	return d.deleteOperatorNamespaceConfig(cheCtx)
}

// syncOperatorNamespaceConfig copies devworkspace-config into the DevWorkspace Operator
// namespace. The copy has no ownerReference: CheCluster is in another namespace, and
// cross-namespace owner references are not garbage-collected. Finalize removes the copy
// by label. When both operators share a namespace, the Che-namespace object is the copy.
func (d *DevWorkspaceConfigReconciler) syncOperatorNamespaceConfig(
	cheCtx *chetypes.CheContext,
	config *controllerv1alpha1.OperatorConfiguration,
) error {
	if cheCtx.DWONamespace == cheCtx.CheCluster.Namespace {
		return nil
	}

	labels := devWorkspaceOperatorNamespaceLabels(cheCtx.CheCluster.Namespace)
	dwoc := &controllerv1alpha1.DevWorkspaceOperatorConfig{
		TypeMeta: metav1.TypeMeta{
			Kind:       "DevWorkspaceOperatorConfig",
			APIVersion: controllerv1alpha1.GroupVersion.String(),
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:      devWorkspaceConfigName,
			Namespace: cheCtx.DWONamespace,
			Labels:    labels,
		},
		Config: config.DeepCopy(),
	}

	// The operator namespace is outside the CheCluster namespace, so sync through the
	// API server: a cache that has not yet observed the previous write cannot turn the
	// next sync into a conflicting create.
	if err := cheCtx.ClusterAPI.NonCachingClientWrapper.Sync(
		cheCtx.Context,
		dwoc,
		&clientwrapper.SyncOptions{
			MergeLabels:        true,
			MergeAnnotations:   true,
			PreserveFinalizers: true,
			DiffOpts:           diffs.DevWorkspaceOperatorConfig(slices.Collect(maps.Keys(labels))),
		},
	); err != nil {
		return fmt.Errorf("failed to sync DevWorkspaceOperatorConfig %s/%s: %w", dwoc.Namespace, dwoc.Name, err)
	}

	return nil
}

// deleteOperatorNamespaceConfig removes the operator-namespace devworkspace-config written
// for this CheCluster. The Che-namespace object is left for ownerReference garbage collection.
// An object with the same name that this operator did not label is left in place.
func (d *DevWorkspaceConfigReconciler) deleteOperatorNamespaceConfig(cheCtx *chetypes.CheContext) error {
	// The DevWorkspace Operator namespace is not resolved when finalizers run,
	// so the copy is found by label across namespaces.
	list := &controllerv1alpha1.DevWorkspaceOperatorConfigList{}
	if _, err := cheCtx.ClusterAPI.NonCachingClientWrapper.List(
		cheCtx.Context,
		list,
		client.MatchingLabels(devWorkspaceOperatorNamespaceSelector(cheCtx.CheCluster.Namespace)),
	); err != nil {
		return fmt.Errorf("failed to list DevWorkspaceOperatorConfigs: %w", err)
	}

	for i := range list.Items {
		item := &list.Items[i]
		if item.Name != devWorkspaceConfigName || item.Namespace == cheCtx.CheCluster.Namespace {
			continue
		}

		if err := cheCtx.ClusterAPI.NonCachingClientWrapper.DeleteByKeyIgnoreNotFound(
			cheCtx.Context,
			types.NamespacedName{Name: item.Name, Namespace: item.Namespace},
			item,
		); err != nil {
			return fmt.Errorf("failed to delete DevWorkspaceOperatorConfig %s/%s: %w", item.Namespace, item.Name, err)
		}
	}

	return nil
}

// devWorkspaceOperatorNamespaceLabels returns the labels of the operator-namespace
// devworkspace-config written for the CheCluster in the given namespace.
func devWorkspaceOperatorNamespaceLabels(cheNamespace string) map[string]string {
	labels := chelabels.GetStandardLabels(devWorkspaceConfigName)
	labels[constants.CheEclipseOrgNamespace] = cheNamespace

	return labels
}

// devWorkspaceOperatorNamespaceSelector returns the labels that identify the
// operator-namespace devworkspace-config written for the CheCluster in the given namespace.
func devWorkspaceOperatorNamespaceSelector(cheNamespace string) map[string]string {
	return map[string]string{
		constants.KubernetesPartOfLabelKey:    constants.CheEclipseOrg,
		constants.KubernetesComponentLabelKey: devWorkspaceConfigName,
		constants.CheEclipseOrgNamespace:      cheNamespace,
	}
}

func updateWorkspaceConfig(cheCtx *chetypes.CheContext, operatorConfig *controllerv1alpha1.OperatorConfiguration) error {
	cheCluster := cheCtx.CheCluster
	devEnvironments := &cheCluster.Spec.DevEnvironments
	if operatorConfig.Workspace == nil {
		operatorConfig.Workspace = &controllerv1alpha1.WorkspaceConfig{}
	}

	if err := updateWorkspaceStorageConfig(devEnvironments, operatorConfig.Workspace); err != nil {
		return err
	}

	updateWorkspaceServiceAccountConfig(devEnvironments, operatorConfig.Workspace)

	updateWorkspacePodSchedulerNameConfig(devEnvironments, operatorConfig.Workspace)

	updateScheduling(cheCtx, operatorConfig.Workspace)

	updateWorkspaceRuntimeClassNameConfig(devEnvironments, operatorConfig.Workspace)

	updateProjectCloneConfig(devEnvironments, operatorConfig.Workspace)

	if err := updateSecurityContext(operatorConfig, cheCluster); err != nil {
		return err
	}

	updateStartTimeout(operatorConfig, devEnvironments.StartTimeoutSeconds)

	updatePersistUserHomeConfig(devEnvironments.PersistUserHome, operatorConfig.Workspace)

	updateWorkspaceImagePullPolicy(devEnvironments.ImagePullPolicy, operatorConfig.Workspace)

	updateWorkspaceDefaultContainerResources(devEnvironments.DefaultContainerResources, operatorConfig.Workspace)

	updateWorkspaceContainerResourceCaps(devEnvironments.ContainerResourceCaps, operatorConfig.Workspace)

	updateAnnotations(cheCtx.CheCluster, operatorConfig.Workspace)

	updateIgnoredUnrecoverableEvents(devEnvironments.IgnoredUnrecoverableEvents, operatorConfig.Workspace)

	updateHostUsers(cheCtx.CheCluster, operatorConfig.Workspace)

	updateInitContainers(devEnvironments, operatorConfig.Workspace)

	if err := updateTLSCertificateConfigmapRef(cheCtx, operatorConfig); err != nil {
		return err
	}

	if err := updateNetworkPolicy(cheCtx, operatorConfig.Workspace); err != nil {
		return err
	}

	// If the CheCluster has a configured proxy, or if the Che Operator has detected a proxy configuration,
	// we need to disable automatic proxy handling in the DevWorkspace Operator as its implementation collides
	// with ours -- they set environment variables the deployment spec explicitly, which overrides the proxy-settings
	// automount configmap.
	if cheCtx.Proxy.IsPresent() {
		if operatorConfig.Routing == nil {
			operatorConfig.Routing = &controllerv1alpha1.RoutingConfig{}
		}
		disableDWOProxy(operatorConfig.Routing)
	}

	operatorConfig.Workspace.DeploymentStrategy = v1.DeploymentStrategyType(utils.ValueOrDef(string(devEnvironments.DeploymentStrategy), constants.DefaultDeploymentStrategy))
	return nil
}

func updateWorkspaceDefaultContainerResources(resources *corev1.ResourceRequirements, workspace *controllerv1alpha1.WorkspaceConfig) {
	workspace.DefaultContainerResources = resources
}

func updateWorkspaceContainerResourceCaps(resources *corev1.ResourceRequirements, workspace *controllerv1alpha1.WorkspaceConfig) {
	workspace.ContainerResourceCaps = resources
}

func updateSecurityContext(operatorConfig *controllerv1alpha1.OperatorConfiguration, cheCluster *chev2.CheCluster) error {
	operatorConfig.Workspace.ContainerSecurityContext = nil
	if cheCluster.IsContainerRunCapabilitiesEnabled() {
		if cheCluster.Spec.DevEnvironments.ContainerRunConfiguration != nil {
			operatorConfig.Workspace.ContainerSecurityContext = cheCluster.Spec.DevEnvironments.ContainerRunConfiguration.ContainerSecurityContext
		}
	} else if cheCluster.IsContainerBuildCapabilitiesEnabled() {
		// for backward compatibility, try old way get Container Security Context
		// when container build capabilities enabled
		if containerSecurityContext, err := getContainerSecurityContextForBuildCapabilitiesFromEnv(); err != nil {
			return err
		} else if containerSecurityContext != nil {
			operatorConfig.Workspace.ContainerSecurityContext = containerSecurityContext
		}
	} else if cheCluster.Spec.DevEnvironments.Security.ContainerSecurityContext != nil {
		operatorConfig.Workspace.ContainerSecurityContext = cheCluster.Spec.DevEnvironments.Security.ContainerSecurityContext
	}

	operatorConfig.Workspace.PodSecurityContext = nil
	if cheCluster.Spec.DevEnvironments.Security.PodSecurityContext != nil {
		operatorConfig.Workspace.PodSecurityContext = cheCluster.Spec.DevEnvironments.Security.PodSecurityContext
	}
	return nil
}

func updateStartTimeout(operatorConfig *controllerv1alpha1.OperatorConfiguration, startTimeoutSeconds *int32) {
	if startTimeoutSeconds == nil {
		// Allow the default start timeout of 5 minutes to be used if devEnvironments.StartTimeoutSeconds is unset
		operatorConfig.Workspace.ProgressTimeout = ""
	} else {
		operatorConfig.Workspace.ProgressTimeout = fmt.Sprintf("%ds", *startTimeoutSeconds)
	}
}

func updateWorkspaceStorageConfig(devEnvironments *chev2.CheClusterDevEnvironments, workspaceConfig *controllerv1alpha1.WorkspaceConfig) error {
	pvcStrategy := utils.ValueOrDef(devEnvironments.Storage.PvcStrategy, constants.DefaultPvcStorageStrategy)
	isPerWorkspacePVCStorageStrategy := pvcStrategy == constants.PerWorkspacePVCStorageStrategy
	pvc := map[string]*chev2.PVC{
		constants.PerUserPVCStorageStrategy:      devEnvironments.Storage.PerUserStrategyPvcConfig,
		constants.CommonPVCStorageStrategy:       devEnvironments.Storage.PerUserStrategyPvcConfig,
		constants.PerWorkspacePVCStorageStrategy: devEnvironments.Storage.PerWorkspaceStrategyPvcConfig,
	}[pvcStrategy]
	workspaceConfig.StorageAccessMode = nil
	workspaceConfig.StorageClassName = nil
	workspaceConfig.DefaultStorageSize = nil
	if pvc != nil {
		workspaceConfig.StorageAccessMode = pvc.StorageAccessMode
		if pvc.StorageClass != "" {
			workspaceConfig.StorageClassName = &pvc.StorageClass
		}

		if pvc.ClaimSize != "" {
			if workspaceConfig.DefaultStorageSize == nil {
				workspaceConfig.DefaultStorageSize = &controllerv1alpha1.StorageSizes{}
			}

			pvcSize, err := resource.ParseQuantity(pvc.ClaimSize)
			if err != nil {
				return err
			}

			if isPerWorkspacePVCStorageStrategy {
				workspaceConfig.DefaultStorageSize.PerWorkspace = &pvcSize
			} else {
				workspaceConfig.DefaultStorageSize.Common = &pvcSize
			}
		}
	}
	return nil
}

func updatePersistUserHomeConfig(persistentHomeConfig *chev2.PersistentHomeConfig, workspaceConfig *controllerv1alpha1.WorkspaceConfig) {
	workspaceConfig.PersistUserHome = nil
	if persistentHomeConfig != nil {
		workspaceConfig.PersistUserHome = &controllerv1alpha1.PersistentHomeConfig{}
		workspaceConfig.PersistUserHome.Enabled = persistentHomeConfig.Enabled
		workspaceConfig.PersistUserHome.DisableInitContainer = persistentHomeConfig.DisableInitContainer
	}
}

func updateWorkspaceImagePullPolicy(imagePullPolicy corev1.PullPolicy, workspaceConfig *controllerv1alpha1.WorkspaceConfig) {
	workspaceConfig.ImagePullPolicy = string(imagePullPolicy)
}

func updateAnnotations(cheCluster *chev2.CheCluster, workspaceConfig *controllerv1alpha1.WorkspaceConfig) {
	workspaceConfig.PodAnnotations = cheCluster.Spec.DevEnvironments.WorkspacesPodAnnotations

	if cheCluster.IsContainerRunCapabilitiesEnabled() &&
		cheCluster.Spec.DevEnvironments.ContainerRunConfiguration != nil &&
		len(cheCluster.Spec.DevEnvironments.ContainerRunConfiguration.WorkspacesPodAnnotations) > 0 {

		if workspaceConfig.PodAnnotations == nil {
			workspaceConfig.PodAnnotations = map[string]string{}
		}

		maps.Copy(workspaceConfig.PodAnnotations, cheCluster.Spec.DevEnvironments.ContainerRunConfiguration.WorkspacesPodAnnotations)
	}
}

func updateIgnoredUnrecoverableEvents(ignoredUnrecoverableEvents []string, workspaceConfig *controllerv1alpha1.WorkspaceConfig) {
	if len(ignoredUnrecoverableEvents) == 0 {
		// Keep it nil to prevent endless reconciling
		workspaceConfig.IgnoredUnrecoverableEvents = nil
		return
	}
	workspaceConfig.IgnoredUnrecoverableEvents = ignoredUnrecoverableEvents
}

func updateWorkspaceServiceAccountConfig(devEnvironments *chev2.CheClusterDevEnvironments, workspaceConfig *controllerv1alpha1.WorkspaceConfig) {
	isNamespaceAutoProvisioned := ptr.Deref(devEnvironments.DefaultNamespace.AutoProvision, constants.DefaultAutoProvision)

	workspaceConfig.ServiceAccount = &controllerv1alpha1.ServiceAccountConfig{
		ServiceAccountName:   devEnvironments.ServiceAccount,
		ServiceAccountTokens: devEnvironments.ServiceAccountTokens,
		// If user's Namespace is not auto provisioned (is pre-created by admin), then ServiceAccount must be pre-created as well
		DisableCreation: ptr.To(!isNamespaceAutoProvisioned && devEnvironments.ServiceAccount != ""),
	}

	if len(workspaceConfig.ServiceAccount.ServiceAccountTokens) == 0 {
		// Keep it nil to prevent endless reconciling
		workspaceConfig.ServiceAccount.ServiceAccountTokens = nil
	}
}

func updateWorkspacePodSchedulerNameConfig(devEnvironments *chev2.CheClusterDevEnvironments, workspaceConfig *controllerv1alpha1.WorkspaceConfig) {
	workspaceConfig.SchedulerName = devEnvironments.PodSchedulerName
}

func updateWorkspaceRuntimeClassNameConfig(devEnvironments *chev2.CheClusterDevEnvironments, workspaceConfig *controllerv1alpha1.WorkspaceConfig) {
	workspaceConfig.RuntimeClassName = devEnvironments.RuntimeClassName
}

func updateProjectCloneConfig(devEnvironments *chev2.CheClusterDevEnvironments, workspaceConfig *controllerv1alpha1.WorkspaceConfig) {
	if devEnvironments.ProjectCloneContainer == nil {
		workspaceConfig.ProjectCloneConfig = nil
		return
	}
	if workspaceConfig.ProjectCloneConfig == nil {
		workspaceConfig.ProjectCloneConfig = &controllerv1alpha1.ProjectCloneConfig{}
	}
	container := devEnvironments.ProjectCloneContainer

	workspaceConfig.ProjectCloneConfig.Image = container.Image
	workspaceConfig.ProjectCloneConfig.ImagePullPolicy = container.ImagePullPolicy
	workspaceConfig.ProjectCloneConfig.Env = container.Env
	workspaceConfig.ProjectCloneConfig.Resources = cheResourcesToCoreV1Resources(container.Resources)
}

func updateHostUsers(cheCluster *chev2.CheCluster, workspaceConfig *controllerv1alpha1.WorkspaceConfig) {
	if cheCluster.IsContainerRunCapabilitiesEnabled() {
		workspaceConfig.HostUsers = ptr.To(false)
	} else {
		workspaceConfig.HostUsers = nil
	}
}

func updateInitContainers(devEnvironments *chev2.CheClusterDevEnvironments, workspaceConfig *controllerv1alpha1.WorkspaceConfig) {
	workspaceConfig.InitContainers = devEnvironments.InitContainers
}

func updateTLSCertificateConfigmapRef(cheCtx *chetypes.CheContext, operatorConfig *controllerv1alpha1.OperatorConfiguration) error {
	cm := &corev1.ConfigMap{}
	exists, err := cheCtx.ClusterAPI.ClientWrapper.GetIgnoreNotFound(
		context.TODO(),
		types.NamespacedName{
			Name:      tls.CheMergedCABundleCertsCMName,
			Namespace: cheCtx.CheCluster.Namespace,
		},
		cm,
	)

	if err != nil {
		return fmt.Errorf("failed to get ConfigMap %s: %w", tls.CheMergedCABundleCertsCMName, err)
	}

	if exists && len(cm.Data) > 0 {
		if operatorConfig.Routing == nil {
			operatorConfig.Routing = &controllerv1alpha1.RoutingConfig{}
		}

		operatorConfig.Routing.TLSCertificateConfigmapRef = &controllerv1alpha1.ConfigmapReference{
			Name:      tls.CheMergedCABundleCertsCMName,
			Namespace: cheCtx.CheCluster.Namespace,
		}
	} else {
		if operatorConfig.Routing != nil {
			operatorConfig.Routing.TLSCertificateConfigmapRef = nil
		}
	}

	return nil
}

func disableDWOProxy(routingConfig *controllerv1alpha1.RoutingConfig) {
	// Since we create proxy configmaps to mount proxy settings, we want to disable
	// proxy handling in DWO; otherwise the env vars added by DWO will override the env
	// vars we intend to mount via configmap.
	routingConfig.ProxyConfig = &controllerv1alpha1.Proxy{}
	routingConfig.ProxyConfig.HttpProxy = ptr.To("")
	routingConfig.ProxyConfig.HttpsProxy = ptr.To("")
	routingConfig.ProxyConfig.NoProxy = ptr.To("")
}

// Returns the default container security context required for container builds from environment variable.
// Returns an error if the default container security context could not be retrieved.
func getContainerSecurityContextForBuildCapabilitiesFromEnv() (*corev1.SecurityContext, error) {
	containerSecurityContext := &corev1.SecurityContext{}
	err := json.Unmarshal([]byte(defaults.GetDevEnvironmentsContainerSecurityContext()), &containerSecurityContext)
	if err != nil {
		return nil, err
	}
	return containerSecurityContext, nil
}

// cheResourcesToCoreV1Resources converts a Che resources struct to the usual Kubernetes object by directly copying fields.
// It does not set any default values or include logic for removing requests/limits that are set to "0" as it is intended
// to prepare resources for the DevWorkspace Operator, which has its own defaults and handling of "0" values.
func cheResourcesToCoreV1Resources(resources *chev2.ResourceRequirements) *corev1.ResourceRequirements {
	if resources == nil {
		return nil
	}

	result := &corev1.ResourceRequirements{}
	if resources.Limits != nil {
		result.Limits = corev1.ResourceList{}
		if resources.Limits.Memory != nil {
			result.Limits[corev1.ResourceMemory] = *resources.Limits.Memory
		}
		if resources.Limits.Cpu != nil {
			result.Limits[corev1.ResourceCPU] = *resources.Limits.Cpu
		}
	}
	if resources.Requests != nil {
		result.Requests = corev1.ResourceList{}
		if resources.Requests.Memory != nil {
			result.Requests[corev1.ResourceMemory] = *resources.Requests.Memory
		}
		if resources.Requests.Cpu != nil {
			result.Requests[corev1.ResourceCPU] = *resources.Requests.Cpu
		}
	}
	return result
}

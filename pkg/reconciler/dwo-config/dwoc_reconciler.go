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

package dwoconfig

import (
	"encoding/json"
	"fmt"
	"maps"

	controllerv1alpha1 "github.com/devfile/devworkspace-operator/apis/controller/v1alpha1"
	dwoconfig "github.com/devfile/devworkspace-operator/pkg/config"
	chev2 "github.com/eclipse-che/che-operator/api/v2"
	"github.com/eclipse-che/che-operator/pkg/common/chelabels"
	"github.com/eclipse-che/che-operator/pkg/common/chetypes"
	"github.com/eclipse-che/che-operator/pkg/common/constants"
	defaults "github.com/eclipse-che/che-operator/pkg/common/operator-defaults"
	"github.com/eclipse-che/che-operator/pkg/common/utils"
	"github.com/eclipse-che/che-operator/pkg/deploy/tls"
	"github.com/eclipse-che/che-operator/pkg/provision/resources"
	"github.com/eclipse-che/che-operator/pkg/reconciler"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
)

const (
	DevWorkspaceOperatorConfigResourceName = "devworkspace-config"

	defaultPvcStorageStrategy      = "per-user"
	perUserPVCStorageStrategy      = "per-user"
	perWorkspacePVCStorageStrategy = "per-workspace"
	ephemeralPVCStorageStrategy    = "ephemeral"
	commonPVCStorageStrategy       = "common"
	defaultDeploymentStrategy      = "Recreate"
)

type DevWorkspaceConfigReconciler struct {
	reconciler.Reconcilable
}

func NewReconciler() *DevWorkspaceConfigReconciler {
	return &DevWorkspaceConfigReconciler{}
}

func (r *DevWorkspaceConfigReconciler) Reconcile(cheCtx *chetypes.CheContext) (reconcile.Result, bool, error) {
	if err := r.syncAll(cheCtx); err != nil {
		return reconcile.Result{},
			false,
			fmt.Errorf("failed to reconcile DevWorkspace operator config: %w", err)
	}

	return reconcile.Result{}, true, nil
}

func (r *DevWorkspaceConfigReconciler) Finalize(_ *chetypes.CheContext) error {
	return nil
}

// syncAll reads the existing DevWorkspaceOperatorConfig, updates only the fields
// managed by the Che operator, and syncs the result. Unlike resources fully owned
// by the operator (e.g. Service, ConfigMap), the DevWorkspaceOperatorConfig is not
// built from scratch: che-operator manages only a subset of its fields, so fields
// set by an admin must be preserved.
func (r *DevWorkspaceConfigReconciler) syncAll(cheCtx *chetypes.CheContext) error {
	dwoc := &controllerv1alpha1.DevWorkspaceOperatorConfig{}

	exists, err := resources.DWOC.Get(cheCtx, DevWorkspaceOperatorConfigResourceName, cheCtx.CheCluster.Namespace, dwoc)
	if err != nil {
		return err
	}
	if !exists {
		dwoc = &controllerv1alpha1.DevWorkspaceOperatorConfig{
			ObjectMeta: metav1.ObjectMeta{
				Name:      DevWorkspaceOperatorConfigResourceName,
				Namespace: cheCtx.CheCluster.Namespace,
				Labels:    chelabels.GetStandardLabels(defaults.GetCheFlavor()),
			},
			TypeMeta: metav1.TypeMeta{
				Kind:       "DevWorkspaceOperatorConfig",
				APIVersion: controllerv1alpha1.GroupVersion.String(),
			},
		}
	}

	if dwoc.Config == nil {
		dwoc.Config = &controllerv1alpha1.OperatorConfiguration{}
	}
	if dwoc.Config.Workspace == nil {
		dwoc.Config.Workspace = &controllerv1alpha1.WorkspaceConfig{}
	}

	if err := updateOperatorConfig(cheCtx, dwoc.Config); err != nil {
		return err
	}

	return resources.DWOC.Sync(cheCtx, dwoc)
}

func updateOperatorConfig(cheCtx *chetypes.CheContext, operatorConfig *controllerv1alpha1.OperatorConfiguration) error {
	devEnvironments := &cheCtx.CheCluster.Spec.DevEnvironments

	isContainerRunCapabilitiesEnabled := cheCtx.CheCluster.IsContainerRunCapabilitiesEnabled()
	isContainerBuildCapabilitiesEnabled := cheCtx.CheCluster.IsContainerBuildCapabilitiesEnabled()

	updateServiceAccountConfig(devEnvironments, operatorConfig)
	updatePodSchedulerName(devEnvironments, operatorConfig)
	updateScheduling(devEnvironments, operatorConfig)
	updateRuntimeClassName(devEnvironments, operatorConfig)
	updateProjectCloneConfig(devEnvironments, operatorConfig)
	updateProgressTimeout(devEnvironments, operatorConfig)
	updatePersistUserHome(devEnvironments, operatorConfig)
	updateImagePullPolicy(devEnvironments, operatorConfig)
	updateDefaultContainerResources(devEnvironments, operatorConfig)
	updateContainerResourceCaps(devEnvironments, operatorConfig)
	updatePodAnnotations(devEnvironments, isContainerRunCapabilitiesEnabled, operatorConfig)
	updateIgnoredUnrecoverableEvents(devEnvironments, operatorConfig)
	updateHostUsers(cheCtx, operatorConfig)
	updateInitContainers(devEnvironments, operatorConfig)
	updateDeploymentStrategy(devEnvironments, operatorConfig)
	updateProxyConfig(cheCtx, operatorConfig)

	if err := updateSecurityContext(devEnvironments, isContainerRunCapabilitiesEnabled, isContainerBuildCapabilitiesEnabled, operatorConfig); err != nil {
		return err
	}
	if err := updateStorageConfig(devEnvironments, operatorConfig); err != nil {
		return err
	}
	if err := updateTLSCertificateConfigmapRef(cheCtx, operatorConfig); err != nil {
		return err
	}
	if err := updateNetworkPolicy(cheCtx, operatorConfig); err != nil {
		return err
	}

	return nil
}

func updateDeploymentStrategy(devEnvironments *chev2.CheClusterDevEnvironments, operatorConfig *controllerv1alpha1.OperatorConfiguration) {
	operatorConfig.Workspace.DeploymentStrategy = utils.ValueOrDef(devEnvironments.DeploymentStrategy, defaultDeploymentStrategy)
}

func updateDefaultContainerResources(devEnvironments *chev2.CheClusterDevEnvironments, operatorConfig *controllerv1alpha1.OperatorConfiguration) {
	operatorConfig.Workspace.DefaultContainerResources = devEnvironments.DefaultContainerResources
}

func updateContainerResourceCaps(devEnvironments *chev2.CheClusterDevEnvironments, operatorConfig *controllerv1alpha1.OperatorConfiguration) {
	operatorConfig.Workspace.ContainerResourceCaps = devEnvironments.ContainerResourceCaps
}

func updateSecurityContext(
	devEnvironments *chev2.CheClusterDevEnvironments,
	isContainerRunCapabilitiesEnabled bool,
	isContainerBuildCapabilitiesEnabled bool,
	operatorConfig *controllerv1alpha1.OperatorConfiguration,
) error {
	operatorConfig.Workspace.ContainerSecurityContext = nil

	if isContainerRunCapabilitiesEnabled {
		if devEnvironments.ContainerRunConfiguration != nil {
			operatorConfig.Workspace.ContainerSecurityContext = devEnvironments.ContainerRunConfiguration.ContainerSecurityContext
		}
	} else if isContainerBuildCapabilitiesEnabled {
		// for backward compatibility, try old way get Container Security Context
		// when container build capabilities enabled
		if containerSecurityContext, err := getContainerSecurityContextForBuildCapabilitiesFromEnv(); err != nil {
			return err
		} else if containerSecurityContext != nil {
			operatorConfig.Workspace.ContainerSecurityContext = containerSecurityContext
		}
	} else if devEnvironments.Security.ContainerSecurityContext != nil {
		operatorConfig.Workspace.ContainerSecurityContext = devEnvironments.Security.ContainerSecurityContext
	}

	operatorConfig.Workspace.PodSecurityContext = devEnvironments.Security.PodSecurityContext

	return nil
}

func updateScheduling(devEnvironments *chev2.CheClusterDevEnvironments, operatorConfig *controllerv1alpha1.OperatorConfiguration) {
	operatorConfig.Workspace.TopologySpreadConstraints = nil
	operatorConfig.Workspace.PodAffinity = devEnvironments.PodAffinity.DeepCopy()
	operatorConfig.Workspace.PodAntiAffinity = devEnvironments.PodAntiAffinity.DeepCopy()

	if devEnvironments.TopologySpreadConstraints != nil {
		operatorConfig.Workspace.TopologySpreadConstraints = make([]corev1.TopologySpreadConstraint, len(devEnvironments.TopologySpreadConstraints))
		for i := range devEnvironments.TopologySpreadConstraints {
			devEnvironments.TopologySpreadConstraints[i].DeepCopyInto(&operatorConfig.Workspace.TopologySpreadConstraints[i])
		}
	}
}

func updateProgressTimeout(devEnvironments *chev2.CheClusterDevEnvironments, operatorConfig *controllerv1alpha1.OperatorConfiguration) {
	// Allow the default start timeout of 5 minutes to be used if devEnvironments.StartTimeoutSeconds is unset
	operatorConfig.Workspace.ProgressTimeout = ""

	if devEnvironments.StartTimeoutSeconds != nil {
		operatorConfig.Workspace.ProgressTimeout = fmt.Sprintf("%ds", *devEnvironments.StartTimeoutSeconds)
	}
}

func updateStorageConfig(devEnvironments *chev2.CheClusterDevEnvironments, operatorConfig *controllerv1alpha1.OperatorConfiguration) error {
	operatorConfig.Workspace.StorageAccessMode = nil
	operatorConfig.Workspace.StorageClassName = nil
	operatorConfig.Workspace.DefaultStorageSize = nil

	pvcStrategy := utils.ValueOrDef(devEnvironments.Storage.PvcStrategy, defaultPvcStorageStrategy)

	pvcConfig := map[string]*chev2.PVC{
		perUserPVCStorageStrategy:      devEnvironments.Storage.PerUserStrategyPvcConfig,
		perWorkspacePVCStorageStrategy: devEnvironments.Storage.PerWorkspaceStrategyPvcConfig,
		commonPVCStorageStrategy:       devEnvironments.Storage.PerUserStrategyPvcConfig,
	}[pvcStrategy]

	if pvcConfig != nil {
		operatorConfig.Workspace.StorageAccessMode = pvcConfig.StorageAccessMode
		if pvcConfig.StorageClass != "" {
			operatorConfig.Workspace.StorageClassName = &pvcConfig.StorageClass
		}

		if pvcConfig.ClaimSize != "" {
			operatorConfig.Workspace.DefaultStorageSize = &controllerv1alpha1.StorageSizes{}

			pvcSize, err := resource.ParseQuantity(pvcConfig.ClaimSize)
			if err != nil {
				return err
			}

			if pvcStrategy == perWorkspacePVCStorageStrategy {
				operatorConfig.Workspace.DefaultStorageSize.PerWorkspace = &pvcSize
			} else {
				operatorConfig.Workspace.DefaultStorageSize.Common = &pvcSize
			}
		}
	}

	return nil
}

func updatePersistUserHome(devEnvironments *chev2.CheClusterDevEnvironments, operatorConfig *controllerv1alpha1.OperatorConfiguration) {
	operatorConfig.Workspace.PersistUserHome = nil

	if devEnvironments.PersistUserHome != nil {
		operatorConfig.Workspace.PersistUserHome = &controllerv1alpha1.PersistentHomeConfig{}
		operatorConfig.Workspace.PersistUserHome.Enabled = devEnvironments.PersistUserHome.Enabled
		operatorConfig.Workspace.PersistUserHome.DisableInitContainer = devEnvironments.PersistUserHome.DisableInitContainer
	}
}

func updateImagePullPolicy(devEnvironments *chev2.CheClusterDevEnvironments, operatorConfig *controllerv1alpha1.OperatorConfiguration) {
	operatorConfig.Workspace.ImagePullPolicy = string(devEnvironments.ImagePullPolicy)
}

func updatePodAnnotations(
	devEnvironments *chev2.CheClusterDevEnvironments,
	isContainerRunCapabilitiesEnabled bool,
	operatorConfig *controllerv1alpha1.OperatorConfiguration,
) {
	operatorConfig.Workspace.PodAnnotations = maps.Clone(devEnvironments.WorkspacesPodAnnotations)

	if isContainerRunCapabilitiesEnabled &&
		devEnvironments.ContainerRunConfiguration != nil &&
		len(devEnvironments.ContainerRunConfiguration.WorkspacesPodAnnotations) > 0 {

		operatorConfig.Workspace.PodAnnotations = utils.NonNilMap(operatorConfig.Workspace.PodAnnotations)
		maps.Copy(operatorConfig.Workspace.PodAnnotations, devEnvironments.ContainerRunConfiguration.WorkspacesPodAnnotations)
	}
}

func updateIgnoredUnrecoverableEvents(devEnvironments *chev2.CheClusterDevEnvironments, operatorConfig *controllerv1alpha1.OperatorConfiguration) {
	operatorConfig.Workspace.IgnoredUnrecoverableEvents = nil

	if len(devEnvironments.IgnoredUnrecoverableEvents) != 0 {
		operatorConfig.Workspace.IgnoredUnrecoverableEvents = devEnvironments.IgnoredUnrecoverableEvents
	}
}

func updateServiceAccountConfig(devEnvironments *chev2.CheClusterDevEnvironments, operatorConfig *controllerv1alpha1.OperatorConfiguration) {
	isNamespaceAutoProvisioned := ptr.Deref(devEnvironments.DefaultNamespace.AutoProvision, constants.DefaultAutoProvision)

	operatorConfig.Workspace.ServiceAccount = &controllerv1alpha1.ServiceAccountConfig{
		ServiceAccountName: devEnvironments.ServiceAccount,
		// If user's Namespace is not auto provisioned (is pre-created by admin), then ServiceAccount must be pre-created as well
		DisableCreation: new(!isNamespaceAutoProvisioned && devEnvironments.ServiceAccount != ""),
	}

	if len(devEnvironments.ServiceAccountTokens) != 0 {
		operatorConfig.Workspace.ServiceAccount.ServiceAccountTokens = devEnvironments.ServiceAccountTokens
	}
}

func updatePodSchedulerName(devEnvironments *chev2.CheClusterDevEnvironments, operatorConfig *controllerv1alpha1.OperatorConfiguration) {
	operatorConfig.Workspace.SchedulerName = devEnvironments.PodSchedulerName
}

func updateRuntimeClassName(devEnvironments *chev2.CheClusterDevEnvironments, operatorConfig *controllerv1alpha1.OperatorConfiguration) {
	operatorConfig.Workspace.RuntimeClassName = devEnvironments.RuntimeClassName
}

func updateProjectCloneConfig(devEnvironments *chev2.CheClusterDevEnvironments, operatorConfig *controllerv1alpha1.OperatorConfiguration) {
	operatorConfig.Workspace.ProjectCloneConfig = nil

	if devEnvironments.ProjectCloneContainer == nil {
		return
	}

	operatorConfig.Workspace.ProjectCloneConfig = &controllerv1alpha1.ProjectCloneConfig{
		Image:           devEnvironments.ProjectCloneContainer.Image,
		ImagePullPolicy: devEnvironments.ProjectCloneContainer.ImagePullPolicy,
		Env:             devEnvironments.ProjectCloneContainer.Env,
		Resources:       cheResourcesToCoreV1Resources(devEnvironments.ProjectCloneContainer.Resources),
	}
}

func updateHostUsers(cheCtx *chetypes.CheContext, operatorConfig *controllerv1alpha1.OperatorConfiguration) {
	if cheCtx.CheCluster.IsContainerRunCapabilitiesEnabled() {
		operatorConfig.Workspace.HostUsers = new(false)
	} else {
		operatorConfig.Workspace.HostUsers = nil
	}
}

func updateInitContainers(devEnvironments *chev2.CheClusterDevEnvironments, operatorConfig *controllerv1alpha1.OperatorConfiguration) {
	operatorConfig.Workspace.InitContainers = devEnvironments.InitContainers
}

func updateTLSCertificateConfigmapRef(cheCtx *chetypes.CheContext, operatorConfig *controllerv1alpha1.OperatorConfiguration) error {
	if operatorConfig.Routing != nil {
		operatorConfig.Routing.TLSCertificateConfigmapRef = nil
	}

	cm := &corev1.ConfigMap{}
	exists, err := resources.ConfigMap.Get(cheCtx, tls.CheMergedCABundleCertsCMName, cheCtx.CheCluster.Namespace, cm)
	if err != nil {
		return err
	}

	if exists && len(cm.Data) > 0 {
		if operatorConfig.Routing == nil {
			operatorConfig.Routing = &controllerv1alpha1.RoutingConfig{}
		}
		operatorConfig.Routing.TLSCertificateConfigmapRef = &controllerv1alpha1.ConfigmapReference{
			Name:      tls.CheMergedCABundleCertsCMName,
			Namespace: cheCtx.CheCluster.Namespace,
		}
	}

	return nil
}

func updateProxyConfig(cheCtx *chetypes.CheContext, operatorConfig *controllerv1alpha1.OperatorConfiguration) {
	if cheCtx.Proxy.IsPresent() {
		if operatorConfig.Routing == nil {
			operatorConfig.Routing = &controllerv1alpha1.RoutingConfig{}
		}
		// Since we create proxy configmaps to mount proxy settings, we want to disable
		// proxy handling in DWO; otherwise the env vars added by DWO will override the env
		// vars we intend to mount via configmap.
		operatorConfig.Routing.ProxyConfig = &controllerv1alpha1.Proxy{}
		operatorConfig.Routing.ProxyConfig.HttpProxy = new("")
		operatorConfig.Routing.ProxyConfig.HttpsProxy = new("")
		operatorConfig.Routing.ProxyConfig.NoProxy = new("")
	}
}

func updateNetworkPolicy(cheCtx *chetypes.CheContext, operatorConfig *controllerv1alpha1.OperatorConfiguration) error {
	operatorConfig.Workspace.NetworkPolicy = &controllerv1alpha1.NetworkPolicyConfig{}

	devEnvironments := &cheCtx.CheCluster.Spec.DevEnvironments

	if devEnvironments.Networking != nil && devEnvironments.Networking.NetworkPolicy != nil {
		operatorConfig.Workspace.NetworkPolicy = devEnvironments.Networking.NetworkPolicy.DeepCopy()
	}

	dwoIngressRules, dwoEgressRules, err := dwoconfig.GetDefaultNetworkPolicy(cheCtx.DWONamespace)
	if err != nil {
		return err
	}

	if operatorConfig.Workspace.NetworkPolicy.Ingress == nil {
		operatorConfig.Workspace.NetworkPolicy.Ingress = append(dwoIngressRules, buildAllowFromCheIngressRule(cheCtx.CheCluster.Namespace))
	}

	if operatorConfig.Workspace.NetworkPolicy.Egress == nil {
		operatorConfig.Workspace.NetworkPolicy.Egress = dwoEgressRules
	}

	// Backward compatibility with Che 7.123 and earlier, where workspace isolation was driven by the
	// Che-wide `spec.networking.networkPolicy.enabled` flag and the Che Operator created the
	// NetworkPolicies in the user namespace itself. That no longer happens: the usernamespace
	// controller deletes those legacy policies on OpenShift, and DWO leaves isolation disabled unless
	// `spec.devEnvironments.networking.networkPolicy.enabled` is set explicitly. Without this, an
	// upgrade would silently lose isolation, so carry the legacy setting over — unless the user has
	// already expressed an explicit choice in the devEnvironments section.
	if operatorConfig.Workspace.NetworkPolicy.Enabled == nil && cheCtx.CheCluster.IsNetworkPoliciesEnabled() {
		operatorConfig.Workspace.NetworkPolicy.Enabled = new(true)
	}

	return nil
}

func buildAllowFromCheIngressRule(namespace string) networkingv1.NetworkPolicyIngressRule {
	return networkingv1.NetworkPolicyIngressRule{
		From: []networkingv1.NetworkPolicyPeer{
			{
				NamespaceSelector: &metav1.LabelSelector{
					MatchLabels: map[string]string{"kubernetes.io/metadata.name": namespace},
				},
				PodSelector: &metav1.LabelSelector{
					MatchLabels: map[string]string{constants.KubernetesPartOfLabelKey: constants.CheEclipseOrg},
				},
			},
		},
	}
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

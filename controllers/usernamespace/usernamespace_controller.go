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

package usernamespace

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/eclipse-che/che-operator/pkg/common/cheproxy"
	"github.com/eclipse-che/che-operator/pkg/common/clusterapi"
	"github.com/eclipse-che/che-operator/pkg/common/diffs"
	"github.com/eclipse-che/che-operator/pkg/common/infrastructure"
	"github.com/eclipse-che/che-operator/pkg/provision/resources"
	containercapabilities "github.com/eclipse-che/che-operator/pkg/reconciler/container-capabilities"
	"github.com/eclipse-che/che-operator/pkg/reconciler/proxyconfig"
	rbacv1 "k8s.io/api/rbac/v1"
	"k8s.io/utils/ptr"

	devworkspacedefaults "github.com/eclipse-che/che-operator/controllers/devworkspace/defaults"
	"github.com/eclipse-che/che-operator/controllers/namespacecache"
	"sigs.k8s.io/controller-runtime/pkg/controller"

	"github.com/eclipse-che/che-operator/pkg/common/chetypes"
	"github.com/eclipse-che/che-operator/pkg/common/constants"
	"github.com/eclipse-che/che-operator/pkg/deploy/tls"
	"github.com/eclipse-che/che-operator/pkg/provision/clientwrapper"

	dwconstants "github.com/devfile/devworkspace-operator/pkg/constants"
	chev2 "github.com/eclipse-che/che-operator/api/v2"
	"github.com/eclipse-che/che-operator/pkg/deploy"
	configv1 "github.com/openshift/api/config/v1"
	projectv1 "github.com/openshift/api/project/v1"
	"github.com/sirupsen/logrus"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
)

const (
	userSettingsComponentLabelValue = "user-settings"
	// we're define these here because we're forced to use an older version
	// of devworkspace operator as our dependency due to different go version
	nodeSelectorAnnotation   = "controller.devfile.io/node-selector"
	podTolerationsAnnotation = "controller.devfile.io/pod-tolerations"
)

var (
	logger = ctrl.Log.WithName("usernamespace")
)

type CheUserNamespaceReconciler struct {
	namespaceCache *namespacecache.NamespaceCache

	clusterAPI *clusterapi.ClusterAPI

	dwoNamespace   string
	dwoNamespaceMu sync.RWMutex
}

var _ reconcile.Reconciler = (*CheUserNamespaceReconciler)(nil)

func NewCheUserNamespaceReconciler(namespaceCache *namespacecache.NamespaceCache) *CheUserNamespaceReconciler {
	return &CheUserNamespaceReconciler{clusterAPI: clusterapi.Get(), namespaceCache: namespaceCache}
}

func (r *CheUserNamespaceReconciler) SetupWithManager(mgr ctrl.Manager) error {
	var obj client.Object
	if infrastructure.IsOpenShift() {
		obj = &projectv1.Project{}
	} else {
		obj = &corev1.Namespace{}
	}

	ctx := context.Background()
	bld := ctrl.NewControllerManagedBy(mgr).
		For(obj).
		// The DWO namespace is cached to avoid a cluster-wide pod list on every reconcile.
		// This watch invalidates the cache when the DWO pod is (re)created,
		// so the allow-from-devworkspace-operator network policy stays up to date.
		Watches(&corev1.Pod{}, r.watchRuleForDevWorkspacePod()).
		Watches(&corev1.Secret{}, r.watchRulesForSecrets(ctx)).
		Watches(&corev1.ConfigMap{}, r.watchRulesForConfigMaps(ctx)).
		Watches(&chev2.CheCluster{}, r.triggerAllNamespaces())

	if infrastructure.IsOpenShift() {
		bld.Watches(&configv1.Proxy{}, r.watchClusterProxy())
	}

	// Use controller.TypedOptions to allow to configure 2 controllers for same object being reconciled
	return bld.WithOptions(
		controller.TypedOptions[reconcile.Request]{
			SkipNameValidation: ptr.To(true),
			UsePriorityQueue:   ptr.To(false),
		}).Complete(r)
}

func (r *CheUserNamespaceReconciler) watchRulesForSecrets(ctx context.Context) handler.EventHandler {
	rules := r.commonRules(ctx, constants.SelfSignedCertificateSecretName)
	return handler.EnqueueRequestsFromMapFunc(
		handler.MapFunc(func(ctx context.Context, obj client.Object) []reconcile.Request {
			return namespacecache.AsReconcileRequestsForNamespaces(obj, rules)
		}))
}

func (r *CheUserNamespaceReconciler) commonRules(ctx context.Context, namesInCheClusterNamespace ...string) []namespacecache.EventRule {
	return []namespacecache.EventRule{
		{
			Check: func(o metav1.Object) bool {
				return isLabeledAsUserSettings(o) && r.isInManagedNamespace(ctx, o)
			},
			Namespaces: func(o metav1.Object) []string { return []string{o.GetNamespace()} },
		},
		{
			Check: func(o metav1.Object) bool {
				return r.hasNameAndIsCollocatedWithCheCluster(ctx, o, namesInCheClusterNamespace...)
			},
			Namespaces: func(o metav1.Object) []string { return r.namespaceCache.GetAllKnownNamespaces() },
		},
	}
}

func (r *CheUserNamespaceReconciler) watchRulesForConfigMaps(ctx context.Context) handler.EventHandler {
	rules := r.commonRules(ctx, tls.CheMergedCABundleCertsCMName)
	return handler.EnqueueRequestsFromMapFunc(
		handler.MapFunc(func(ctx context.Context, obj client.Object) []reconcile.Request {
			return namespacecache.AsReconcileRequestsForNamespaces(obj, rules)
		}))
}

func (r *CheUserNamespaceReconciler) hasNameAndIsCollocatedWithCheCluster(ctx context.Context, obj metav1.Object, names ...string) bool {
	for _, n := range names {
		if obj.GetName() == n && r.hasCheCluster(ctx, obj.GetNamespace()) {
			return true
		}
	}

	return false
}

func isLabeledAsUserSettings(obj metav1.Object) bool {
	return obj.GetLabels()[constants.KubernetesComponentLabelKey] == userSettingsComponentLabelValue
}

func (r *CheUserNamespaceReconciler) isInManagedNamespace(ctx context.Context, obj metav1.Object) bool {
	info, err := r.namespaceCache.GetNamespaceInfo(ctx, obj.GetNamespace())
	return err == nil && info != nil && info.IsWorkspaceNamespace
}

// watchClusterProxy only reacts to the cluster-wide proxy configuration named
// 'cluster'; any other Proxy object must not trigger reconciliation of user namespaces.
func (r *CheUserNamespaceReconciler) watchClusterProxy() handler.EventHandler {
	return handler.EnqueueRequestsFromMapFunc(
		handler.MapFunc(func(ctx context.Context, obj client.Object) []reconcile.Request {
			if obj.GetName() != resources.ProxyResourceName {
				return []reconcile.Request{}
			}

			return r.allNamespacesRequests()
		}),
	)
}

func (r *CheUserNamespaceReconciler) triggerAllNamespaces() handler.EventHandler {
	return handler.EnqueueRequestsFromMapFunc(
		handler.MapFunc(func(ctx context.Context, obj client.Object) []reconcile.Request {
			return r.allNamespacesRequests()
		}),
	)
}

func (r *CheUserNamespaceReconciler) allNamespacesRequests() []reconcile.Request {
	nss := r.namespaceCache.GetAllKnownNamespaces()
	ret := make([]reconcile.Request, 0, len(nss))

	for _, ns := range nss {
		ret = append(ret, reconcile.Request{
			NamespacedName: types.NamespacedName{Name: ns},
		})
	}

	return ret
}

func (r *CheUserNamespaceReconciler) hasCheCluster(ctx context.Context, namespace string) bool {
	list := chev2.CheClusterList{}
	if err := r.clusterAPI.Client.List(ctx, &list, client.InNamespace(namespace)); err != nil {
		return false
	}

	return len(list.Items) > 0
}

func (r *CheUserNamespaceReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	if req.Name == "" {
		return ctrl.Result{}, nil
	}

	info, err := r.namespaceCache.ExamineNamespace(ctx, req.Name)
	if err != nil {
		logrus.Errorf("Failed to examine namespace %s for presence of Che user info labels: %v", req.Name, err)
		return ctrl.Result{}, err
	}

	if info == nil || !info.IsWorkspaceNamespace {
		// we're not handling this namespace
		return ctrl.Result{}, nil
	}

	checluster, err := resources.CheCluster.Find(ctx, r.clusterAPI.Client)
	if checluster == nil || err != nil {
		// CheCluster is not found or error occurred, requeue the request
		return ctrl.Result{}, err
	}

	// let's construct the CheContext to be able to use methods from v1 operator
	cheCtx := &chetypes.CheContext{
		CheCluster:   checluster,
		ClusterAPI:   r.clusterAPI,
		Proxy:        &cheproxy.Proxy{},
		Context:      ctx,
		DWONamespace: r.getDWONamespace(),
	}

	// Ensures proxy config is set in CheContext
	result, done, err := proxyconfig.NewReconciler().Reconcile(cheCtx)
	if !done {
		return result, err
	}

	// Deprecated [CRW-6792].
	// All certificates are mounted into /etc/pki/ca-trust/extracted/pem/tls-ca-bundle.pem
	// and automatically added to the system trust store.
	// TODO remove in the future.
	if err = r.reconcileSelfSignedCert(ctx, cheCtx, req.Name, checluster); err != nil {
		logrus.Errorf("Failed to reconcile self-signed certificate into namespace '%s': %v", req.Name, err)
		return ctrl.Result{}, err
	}

	// Deprecated [CRW-6792].
	// All certificates are mounted into /etc/pki/ca-trust/extracted/pem/tls-ca-bundle.pem
	// and automatically added to the system trust store.
	// TODO remove in the future.
	if err = r.reconcileTrustedCerts(ctx, cheCtx, req.Name, checluster); err != nil {
		logrus.Errorf("Failed to reconcile trusted certificates into namespace '%s': %v", req.Name, err)
		return ctrl.Result{}, err
	}

	// Deprecated [CRW-6792].
	// All certificates are mounted into /etc/pki/ca-trust/extracted/pem/tls-ca-bundle.pem
	// and automatically added to the system trust store.
	// TODO remove in the future.
	if err = r.reconcileGitTlsCertificate(ctx, req.Name, checluster, cheCtx); err != nil {
		logrus.Errorf("Failed to reconcile Che git TLS certificate  into namespace '%s': %v", req.Name, err)
		return ctrl.Result{}, err
	}

	if err = r.reconcileUserSettings(cheCtx, req.Name, checluster); err != nil {
		logrus.Errorf("Failed to reconcile user settings into namespace '%s': %v", req.Name, err)
		return ctrl.Result{}, err
	}

	if err = r.reconcileNodeSelectorAndTolerations(ctx, req.Name, checluster, cheCtx); err != nil {
		logrus.Errorf("Failed to reconcile the workspace pod node selector and tolerations in namespace '%s': %v", req.Name, err)
		return ctrl.Result{}, err
	}

	if done, err := r.reconcileSCCPrivileges(
		ctx,
		info.Username,
		req.Name,
		containercapabilities.NewBuildCapability(),
		checluster.IsContainerBuildCapabilitiesEnabled(),
	); !done {
		if err != nil {
			logrus.Errorf("Failed to reconcile the SCC privileges in namespace '%s': %v", req.Name, err)
			return ctrl.Result{}, err
		}
		return ctrl.Result{RequeueAfter: time.Second}, nil
	}

	if done, err := r.reconcileSCCPrivileges(
		ctx,
		info.Username,
		req.Name,
		containercapabilities.NewRunCapability(),
		checluster.IsContainerRunCapabilitiesEnabled(),
	); !done {
		if err != nil {
			logrus.Errorf("Failed to reconcile the SCC privileges in namespace '%s': %v", req.Name, err)
			return ctrl.Result{}, err
		}
		return ctrl.Result{RequeueAfter: time.Second}, nil
	}

	if done, err := r.reconcileAgentSandboxRbac(info.Username, req.Name, cheCtx); !done {
		if err != nil {
			return ctrl.Result{}, err
		}
		return ctrl.Result{RequeueAfter: time.Second}, nil
	}

	if infrastructure.IsOpenShift() {
		// Removes legacy network policies previously provisioned by Che Operator,
		// as DevWorkspace Operator now manages network policy provisioning for DevWorkspaces.
		if err := resources.NetworkPolicy.DeleteAll(cheCtx, req.Name); err != nil {
			return ctrl.Result{}, fmt.Errorf("failed to delete legacy NetworkPolicy in namespace %s: %w", req.Name, err)
		}
	}

	return ctrl.Result{}, nil
}

func (r *CheUserNamespaceReconciler) reconcileSelfSignedCert(ctx context.Context, cheCtx *chetypes.CheContext, targetNs string, checluster *chev2.CheCluster) error {
	if err := deleteLegacyObject("server-cert", &corev1.Secret{}, targetNs, checluster, cheCtx); err != nil {
		return err
	}
	targetCertName := prefixedName("server-cert")

	delSecret := func() error {
		return r.clusterAPI.NonCachingClientWrapper.DeleteByKeyIgnoreNotFound(
			ctx,
			client.ObjectKey{Name: targetCertName, Namespace: targetNs},
			&corev1.Secret{},
		)
	}

	cheCert := &corev1.Secret{}
	if err := r.clusterAPI.Client.Get(ctx, client.ObjectKey{Name: constants.SelfSignedCertificateSecretName, Namespace: checluster.Namespace}, cheCert); err != nil {
		if !errors.IsNotFound(err) {
			return err
		}
		// There is not self-signed cert in the namespace of the checluster, so we have nothing to copy around
		return delSecret()
	}

	if _, ok := cheCert.Data["ca.crt"]; !ok {
		// the secret doesn't contain the certificate. bail out.
		return delSecret()
	}

	targetCert := &corev1.Secret{
		TypeMeta: metav1.TypeMeta{
			Kind:       "Secret",
			APIVersion: "v1",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:      targetCertName,
			Namespace: targetNs,
			Labels: devworkspacedefaults.AddStandardLabelsForComponent(checluster, userSettingsComponentLabelValue, map[string]string{
				dwconstants.DevWorkspaceMountLabel:       "true",
				dwconstants.DevWorkspaceWatchSecretLabel: "true",
			}),
			Annotations: map[string]string{
				dwconstants.DevWorkspaceMountAsAnnotation:   "file",
				dwconstants.DevWorkspaceMountPathAnnotation: "/tmp/che/secret/",
			},
		},
		Data: map[string][]byte{
			"ca.crt": cheCert.Data["ca.crt"],
		},
		Type: cheCert.Type,
	}

	if err := r.clusterAPI.NonCachingClientWrapper.Sync(
		ctx,
		targetCert,
		&clientwrapper.SyncOptions{DiffOpts: deploy.SecretDiffOpts},
	); err != nil {
		return fmt.Errorf("failed to sync Secret %s/%s: %w", targetCert.Namespace, targetCert.Name, err)
	}

	return nil
}

func (r *CheUserNamespaceReconciler) reconcileTrustedCerts(ctx context.Context, cheCtx *chetypes.CheContext, targetNs string, checluster *chev2.CheCluster) error {
	if err := deleteLegacyObject("trusted-ca-certs", &corev1.ConfigMap{}, targetNs, checluster, cheCtx); err != nil {
		return err
	}

	// Remove trusted-ca-certs ConfigMap from the target namespace to reduce the number of ConfigMaps
	// and avoid mounting the same certificates under different paths.
	// See cerificates#syncCheCABundleCerts
	trustedCACertsCMKey := client.ObjectKey{Name: prefixedName("trusted-ca-certs"), Namespace: targetNs}

	return r.clusterAPI.NonCachingClientWrapper.DeleteByKeyIgnoreNotFound(ctx, trustedCACertsCMKey, &corev1.ConfigMap{})
}

func (r *CheUserNamespaceReconciler) reconcileUserSettings(
	cheCtx *chetypes.CheContext,
	targetNs string,
	checluster *chev2.CheCluster,
) error {
	cm2Delete := []string{
		prefixedName("editor-settings"),
		prefixedName("idle-settings"),
		prefixedName("proxy-settings"),
		checluster.Name + "-" + checluster.Namespace + "-proxy-settings", // legacy name
	}

	// delete previously created CMs
	for _, name := range cm2Delete {
		if err := r.clusterAPI.NonCachingClientWrapper.DeleteByKeyIgnoreNotFound(
			cheCtx.Context,
			client.ObjectKey{Name: name, Namespace: targetNs},
			&corev1.ConfigMap{},
		); err != nil {
			return fmt.Errorf("failed to delete ConfigMap %s/%s: %w", targetNs, name, err)
		}
	}

	name := prefixedName("user-settings")

	annotations := map[string]string{
		dwconstants.DevWorkspaceMountAsAnnotation: "env",
	}
	labels := devworkspacedefaults.AddStandardLabelsForComponent(checluster,
		userSettingsComponentLabelValue,
		map[string]string{
			dwconstants.DevWorkspaceMountLabel:          "true",
			dwconstants.DevWorkspaceWatchConfigMapLabel: "true",
		})

	data := map[string]string{}

	// editor download urls
	if len(cheCtx.CheCluster.Spec.DevEnvironments.EditorsDownloadUrls) > 0 {
		for _, editorDownloadUrl := range cheCtx.CheCluster.Spec.DevEnvironments.EditorsDownloadUrls {
			editor := strings.ToUpper(editorDownloadUrl.Editor)
			editor = strings.ReplaceAll(editor, "-", "_")
			editor = strings.ReplaceAll(editor, "/", "_")
			data[fmt.Sprintf("EDITOR_DOWNLOAD_URL_%s", editor)] = editorDownloadUrl.Url
		}
	}

	// idling configuration
	if checluster.Spec.DevEnvironments.SecondsOfInactivityBeforeIdling != nil {
		data["SECONDS_OF_DW_INACTIVITY_BEFORE_IDLING"] = strconv.FormatInt(int64(*checluster.Spec.DevEnvironments.SecondsOfInactivityBeforeIdling), 10)
	}
	if checluster.Spec.DevEnvironments.SecondsOfRunBeforeIdling != nil {
		data["SECONDS_OF_DW_RUN_BEFORE_IDLING"] = strconv.FormatInt(int64(*checluster.Spec.DevEnvironments.SecondsOfRunBeforeIdling), 10)
	}

	// CLI Activity Tracker configuration
	if checluster.Spec.DevEnvironments.CliActivityTracker != nil {
		cw := checluster.Spec.DevEnvironments.CliActivityTracker
		if cw.Enabled != nil && *cw.Enabled {
			data["CLI_ACTIVITY_TRACKER_ENABLED"] = "true"

			if cw.SecondsOfCheckPeriod != nil {
				data["CLI_ACTIVITY_TRACKER_CHECK_PERIOD"] = strconv.FormatInt(int64(*cw.SecondsOfCheckPeriod), 10)
			}

			if cw.SecondsOfActivityWindow != nil {
				data["CLI_ACTIVITY_TRACKER_ACTIVITY_WINDOW"] = strconv.FormatInt(int64(*cw.SecondsOfActivityWindow), 10)
			}

			if cw.SecondsOfGracePeriod != nil {
				data["CLI_ACTIVITY_TRACKER_GRACE_PERIOD"] = strconv.FormatInt(int64(*cw.SecondsOfGracePeriod), 10)
			}

			if cw.SecondsOfMaxProcessAge != nil {
				data["CLI_ACTIVITY_TRACKER_MAX_PROCESS_AGE"] = strconv.FormatInt(int64(*cw.SecondsOfMaxProcessAge), 10)
			}

			if cw.Verbose != nil {
				data["CLI_ACTIVITY_TRACKER_VERBOSE"] = strconv.FormatBool(*cw.Verbose)
			}
		}
	}

	if cheCtx.Proxy.IsPresent() {
		maps.Copy(data, cheCtx.Proxy.AsMap())
	}

	cm := &corev1.ConfigMap{
		TypeMeta: metav1.TypeMeta{
			Kind:       "ConfigMap",
			APIVersion: "v1",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:        name,
			Namespace:   targetNs,
			Labels:      labels,
			Annotations: annotations,
		},
		Data: data,
	}

	if err := r.clusterAPI.NonCachingClientWrapper.Sync(
		cheCtx.Context,
		cm,
		&clientwrapper.SyncOptions{DiffOpts: diffs.ConfigMapEnsureLabels},
	); err != nil {
		return fmt.Errorf("failed to sync ConfigMap %s/%s: %w", cm.Namespace, cm.Name, err)
	}

	return nil
}

func (r *CheUserNamespaceReconciler) reconcileGitTlsCertificate(ctx context.Context, targetNs string, checluster *chev2.CheCluster, cheCtx *chetypes.CheContext) error {
	if err := deleteLegacyObject("git-tls-creds", &corev1.ConfigMap{}, targetNs, checluster, cheCtx); err != nil {
		return err
	}
	targetName := prefixedName("git-tls-creds")
	delConfigMap := func() error {
		return r.clusterAPI.NonCachingClientWrapper.DeleteByKeyIgnoreNotFound(
			ctx,
			client.ObjectKey{Name: targetName, Namespace: targetNs},
			&corev1.ConfigMap{},
		)
	}

	if checluster.Spec.DevEnvironments.TrustedCerts == nil || checluster.Spec.DevEnvironments.TrustedCerts.GitTrustedCertsConfigMapName == "" {
		return delConfigMap()
	}

	gitCert := &corev1.ConfigMap{}

	if err := cheCtx.ClusterAPI.Client.Get(ctx, client.ObjectKey{Name: checluster.Spec.DevEnvironments.TrustedCerts.GitTrustedCertsConfigMapName, Namespace: checluster.Namespace}, gitCert); err != nil {
		if !errors.IsNotFound(err) {
			return err
		}
		return delConfigMap()
	}

	if gitCert.Data[constants.GitSelfSignedCertsConfigMapCertKey] == "" {
		return delConfigMap()
	}

	target := corev1.ConfigMap{
		TypeMeta: metav1.TypeMeta{
			Kind:       "ConfigMap",
			APIVersion: "v1",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:      targetName,
			Namespace: targetNs,
			Labels: devworkspacedefaults.AddStandardLabelsForComponent(checluster, userSettingsComponentLabelValue, map[string]string{
				dwconstants.DevWorkspaceGitTLSLabel:         "true",
				dwconstants.DevWorkspaceMountLabel:          "true",
				dwconstants.DevWorkspaceWatchConfigMapLabel: "true",
			}),
		},
		Data: map[string]string{
			"certificate": gitCert.Data[constants.GitSelfSignedCertsConfigMapCertKey],
		},
	}

	if gitCert.Data[constants.GitSelfSignedCertsConfigMapGitHostKey] != "" {
		target.Data["host"] = gitCert.Data[constants.GitSelfSignedCertsConfigMapGitHostKey]
	}

	if err := r.clusterAPI.NonCachingClientWrapper.Sync(
		ctx,
		&target,
		&clientwrapper.SyncOptions{DiffOpts: diffs.ConfigMapEnsureLabels},
	); err != nil {
		return fmt.Errorf("failed to sync ConfigMap %s/%s: %w", target.Namespace, target.Name, err)
	}

	return nil
}

func (r *CheUserNamespaceReconciler) reconcileNodeSelectorAndTolerations(ctx context.Context, targetNs string, checluster *chev2.CheCluster, cheCtx *chetypes.CheContext) error {
	ns := &corev1.Namespace{}
	if err := r.clusterAPI.Client.Get(ctx, client.ObjectKey{Name: targetNs}, ns); err != nil {
		return err
	}

	nodeSelector := ""
	tolerations := ""

	if len(checluster.Spec.DevEnvironments.NodeSelector) != 0 {
		serialized, err := json.Marshal(checluster.Spec.DevEnvironments.NodeSelector)
		if err != nil {
			return err
		}

		nodeSelector = string(serialized)
	}

	if len(checluster.Spec.DevEnvironments.Tolerations) != 0 {
		serialized, err := json.Marshal(checluster.Spec.DevEnvironments.Tolerations)
		if err != nil {
			return err
		}

		tolerations = string(serialized)
	}

	annos := ns.GetAnnotations()
	if annos == nil {
		annos = map[string]string{}
	}

	if len(nodeSelector) == 0 {
		delete(annos, nodeSelectorAnnotation)
	} else {
		annos[nodeSelectorAnnotation] = nodeSelector
	}

	if len(tolerations) == 0 {
		delete(annos, podTolerationsAnnotation)
	} else {
		annos[podTolerationsAnnotation] = tolerations
	}

	ns.SetAnnotations(annos)

	return r.clusterAPI.Client.Update(ctx, ns)
}

func (r *CheUserNamespaceReconciler) reconcileSCCPrivileges(
	ctx context.Context,
	username string,
	targetNs string,
	containerCapability containercapabilities.ContainerCapability,
	isContainerCapabilitiesEnabled bool,
) (bool, error) {
	if username == "" {
		return true, nil
	}

	if !isContainerCapabilitiesEnabled {
		if err := r.clusterAPI.ClientWrapper.DeleteByKeyIgnoreNotFound(
			ctx,
			types.NamespacedName{Name: containerCapability.GetUserClusterRoleBindingName(), Namespace: targetNs},
			&rbacv1.RoleBinding{},
		); err != nil {
			return false, fmt.Errorf("failed to delete RoleBinding %s/%s: %w", targetNs, containerCapability.GetUserClusterRoleBindingName(), err)
		}

		return true, nil
	}

	// Check ClusterRole existence before RoleBinding creation in order not to produce
	// a dangling RoleBinding referencing a non-existent ClusterRole. When the container
	// build/run capability is enabled in the CheCluster, the main controller requires
	// some time to provision the ClusterRole resource.
	// See pkg/reconciler/container-capabilities/capabilities_reconciler.go
	exists, err := r.clusterAPI.ClientWrapper.GetIgnoreNotFound(
		ctx,
		types.NamespacedName{Name: containerCapability.GetUserRoleName()},
		&rbacv1.ClusterRole{},
	)
	if err != nil {
		return false, fmt.Errorf("failed to get ClusterRole %s: %w", containerCapability.GetUserRoleName(), err)
	}
	if !exists {
		logger.Info(
			fmt.Sprintf("SCC privileges reconciliation skipped because ClusterRole %s is missing", containerCapability.GetUserRoleName()),
			"namespace", targetNs,
		)
		return false, nil
	}

	rb := &rbacv1.RoleBinding{
		TypeMeta: metav1.TypeMeta{
			Kind:       "RoleBinding",
			APIVersion: rbacv1.SchemeGroupVersion.String(),
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:      containerCapability.GetUserClusterRoleBindingName(),
			Namespace: targetNs,
			Labels:    map[string]string{constants.KubernetesPartOfLabelKey: constants.CheEclipseOrg},
		},
		RoleRef: rbacv1.RoleRef{
			Name:     containerCapability.GetUserRoleName(),
			Kind:     "ClusterRole",
			APIGroup: "rbac.authorization.k8s.io",
		},
		Subjects: []rbacv1.Subject{
			{
				Kind:     rbacv1.UserKind,
				APIGroup: "rbac.authorization.k8s.io",
				Name:     username,
			},
		},
	}

	if err := r.clusterAPI.ClientWrapper.Sync(
		ctx,
		rb,
		&clientwrapper.SyncOptions{DiffOpts: diffs.RoleBinding},
	); err != nil {
		return false, fmt.Errorf("failed to sync RoleBinding %s/%s: %w", rb.Namespace, rb.Name, err)
	}

	return true, nil
}

func prefixedName(name string) string {
	return "che-" + name
}

// Deletes object with a legacy name to avoid mounting several ones under the same path
// See https://github.com/eclipse/che/issues/21385
func deleteLegacyObject(name string, objectMeta client.Object, targetNs string, checluster *chev2.CheCluster, cheCtx *chetypes.CheContext) error {
	legacyPrefixedName := checluster.Name + "-" + checluster.Namespace + "-" + name
	key := client.ObjectKey{Name: legacyPrefixedName, Namespace: targetNs}

	err := cheCtx.ClusterAPI.Client.Get(context.TODO(), key, objectMeta)
	if err != nil {
		if errors.IsNotFound(err) {
			return nil
		}
		return err
	}

	err = cheCtx.ClusterAPI.Client.Delete(context.TODO(), objectMeta)
	if err != nil {
		if errors.IsNotFound(err) {
			return nil
		}
		return err
	}

	logrus.Infof("Deleted legacy workspace object: %s name: %s, namespace: %s", clientwrapper.GetObjectType(objectMeta), legacyPrefixedName, targetNs)
	return nil
}

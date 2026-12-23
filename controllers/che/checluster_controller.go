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

package che

import (
	"context"
	"errors"
	"time"

	"github.com/eclipse-che/che-operator/pkg/common/cheerrors"
	"github.com/eclipse-che/che-operator/pkg/common/cheproxy"
	"github.com/eclipse-che/che-operator/pkg/common/clusterapi"
	"github.com/eclipse-che/che-operator/pkg/common/constants"
	"github.com/eclipse-che/che-operator/pkg/deploy/metrics"
	"github.com/eclipse-che/che-operator/pkg/provision/resources"
	"github.com/eclipse-che/che-operator/pkg/reconciler"
	"github.com/eclipse-che/che-operator/pkg/reconciler/agentsandbox"
	"github.com/eclipse-che/che-operator/pkg/reconciler/consolelink"
	containercapabilities "github.com/eclipse-che/che-operator/pkg/reconciler/container-capabilities"
	"github.com/eclipse-che/che-operator/pkg/reconciler/dashboard"
	dwonamespace "github.com/eclipse-che/che-operator/pkg/reconciler/dwo-namespace"
	editorsdefinitions "github.com/eclipse-che/che-operator/pkg/reconciler/editors-definitions"
	"github.com/eclipse-che/che-operator/pkg/reconciler/endpoint"
	kubernetesimagepuller "github.com/eclipse-che/che-operator/pkg/reconciler/kubernetes-image-puller"
	"github.com/eclipse-che/che-operator/pkg/reconciler/labelbackfill"
	"github.com/eclipse-che/che-operator/pkg/reconciler/networkpolicy"
	"github.com/eclipse-che/che-operator/pkg/reconciler/oauthclient"
	pluginregistry "github.com/eclipse-che/che-operator/pkg/reconciler/plugin-registry"
	"github.com/eclipse-che/che-operator/pkg/reconciler/proxyconfig"
	"github.com/eclipse-che/che-operator/pkg/reconciler/selfsignedcert"
	"github.com/eclipse-che/che-operator/pkg/reconciler/specmigration"
	"github.com/eclipse-che/che-operator/pkg/reconciler/workspacebasedomain"
	securityv1 "github.com/openshift/api/security/v1"
	monitoringv1 "github.com/prometheus-operator/prometheus-operator/pkg/apis/monitoring/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/controller"

	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	"github.com/eclipse-che/che-operator/pkg/common/chetypes"
	"github.com/eclipse-che/che-operator/pkg/common/infrastructure"
	"github.com/eclipse-che/che-operator/pkg/common/utils"
	"github.com/eclipse-che/che-operator/pkg/deploy/devworkspace"
	"github.com/eclipse-che/che-operator/pkg/deploy/gateway"
	"github.com/eclipse-che/che-operator/pkg/deploy/openvsx"
	openvsxdatabase "github.com/eclipse-che/che-operator/pkg/deploy/openvsx/openvsx-database"
	openvsxserver "github.com/eclipse-che/che-operator/pkg/deploy/openvsx/openvsx-server"
	"github.com/eclipse-che/che-operator/pkg/deploy/server"
	"github.com/eclipse-che/che-operator/pkg/deploy/tls"

	chev2 "github.com/eclipse-che/che-operator/api/v2"
	"github.com/go-logr/logr"
	configv1 "github.com/openshift/api/config/v1"
	consolev1 "github.com/openshift/api/console/v1"
	oauthv1 "github.com/openshift/api/oauth/v1"
	routev1 "github.com/openshift/api/route/v1"
	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	networking "k8s.io/api/networking/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/handler"
)

// CheClusterReconciler reconciles a CheCluster object
type CheClusterReconciler struct {
	Log               logr.Logger
	clusterAPI        *clusterapi.ClusterAPI
	reconcilerManager *reconciler.ReconcilerManager
	// the namespace to which to limit the reconciliation. If empty, all namespaces are considered
	namespace string
}

// NewReconciler returns a new CheClusterReconciler
func NewReconciler(namespace string) *CheClusterReconciler {
	reconcilerManager := reconciler.NewReconcilerManager()

	// order does matter

	// must be first: populates cheCtx.DWONamespace used by subsequent reconcilers
	reconcilerManager.AddReconciler(dwonamespace.NewReconciler())

	reconcilerManager.AddReconciler(labelbackfill.NewReconciler())
	reconcilerManager.AddReconciler(specmigration.NewReconciler())
	reconcilerManager.AddReconciler(proxyconfig.NewReconciler())

	// we have to expose che endpoint independently of syncing other server
	// resources since che host is used for dashboard deployment and che config map
	reconcilerManager.AddReconciler(endpoint.NewReconciler())
	// detect whether a self-signed certificate is used right after the che endpoint
	// is exposed since the che route/ingress is used to get the certificates chain
	reconcilerManager.AddReconciler(selfsignedcert.NewReconciler())
	reconcilerManager.AddReconciler(tls.NewCertificatesReconciler())

	reconcilerManager.AddReconciler(devworkspace.NewDevWorkspaceConfigReconciler())
	reconcilerManager.AddReconciler(gateway.NewGatewayPermissionsReconciler())
	reconcilerManager.AddReconciler(&networkpolicy.NetworkPoliciesReconciler{})
	reconcilerManager.AddReconciler(workspacebasedomain.NewReconciler())
	if infrastructure.IsOpenShiftOAuthEnabled() {
		reconcilerManager.AddReconciler(oauthclient.NewReconciler())
	}
	reconcilerManager.AddReconciler(pluginregistry.NewReconciler())
	reconcilerManager.AddReconciler(openvsx.NewOpenVSXSecretReconciler())
	reconcilerManager.AddReconciler(openvsxdatabase.NewOpenVSXDatabaseReconciler())
	reconcilerManager.AddReconciler(openvsxserver.NewOpenVSXServerReconciler())
	reconcilerManager.AddReconciler(editorsdefinitions.NewReconciler())
	reconcilerManager.AddReconciler(dashboard.NewReconciler())
	reconcilerManager.AddReconciler(gateway.NewGatewayReconciler())
	reconcilerManager.AddReconciler(server.NewCheServerReconciler())
	reconcilerManager.AddReconciler(kubernetesimagepuller.NewReconciler())

	if infrastructure.IsOpenShift() {
		reconcilerManager.AddReconciler(containercapabilities.NewReconciler())
	}

	if infrastructure.IsConsoleLinkEnabled() {
		reconcilerManager.AddReconciler(consolelink.NewReconciler())
	}

	reconcilerManager.AddReconciler(agentsandbox.NewReconciler())

	if infrastructure.IsServiceMonitorEnabled() {
		reconcilerManager.AddReconciler(metrics.NewMetricsReconciler())
	}

	return &CheClusterReconciler{
		Log:               ctrl.Log.WithName("controllers").WithName("CheCluster"),
		clusterAPI:        clusterapi.Get(),
		namespace:         namespace,
		reconcilerManager: reconcilerManager,
	}
}

// SetupWithManager sets up the controller with the Manager.
func (r *CheClusterReconciler) SetupWithManager(mgr ctrl.Manager) error {
	var toTrustedBundleConfigMapRequestMapper handler.MapFunc = func(ctx context.Context, obj client.Object) []reconcile.Request {
		isTrusted, reconcileRequest := IsTrustedBundleConfigMap(ctx, r.clusterAPI.Client, obj)
		if isTrusted {
			return []reconcile.Request{reconcileRequest}
		}
		return []reconcile.Request{}
	}

	var toEclipseCheRelatedObjRequestMapper handler.MapFunc = func(ctx context.Context, obj client.Object) []reconcile.Request {
		isEclipseCheRelatedObj, reconcileRequest := IsEclipseCheRelatedObj(ctx, r.clusterAPI.Client, obj)
		if isEclipseCheRelatedObj {
			return []reconcile.Request{reconcileRequest}
		}
		return []reconcile.Request{}
	}

	var toDevWorkspaceOperatorPodRequestMapper handler.MapFunc = func(
		ctx context.Context,
		obj client.Object,
	) []reconcile.Request {
		isDevWorkspaceOperatorPod, reconcileRequest := mapDevWorkspaceOperatorPodToCheCluster(ctx, r.clusterAPI.Client, obj)
		if isDevWorkspaceOperatorPod {
			return []reconcile.Request{reconcileRequest}
		}
		return []reconcile.Request{}
	}

	var toOperatorManagedObjRequestMapper handler.MapFunc = func(ctx context.Context, obj client.Object) []reconcile.Request {
		isOperatorManagedObj, reconcileRequest := IsOperatorManaged(ctx, r.clusterAPI.Client, obj)
		if isOperatorManagedObj {
			return []reconcile.Request{reconcileRequest}
		}
		return []reconcile.Request{}
	}

	var toOperatorManagedClusterObjRequestMapper handler.MapFunc = func(
		ctx context.Context,
		obj client.Object,
	) []reconcile.Request {
		isOperatorManagedClusterObj, reconcileRequest := mapOperatorManagedClusterObjToCheCluster(
			ctx,
			r.clusterAPI.Client,
			obj,
		)
		if isOperatorManagedClusterObj {
			return []reconcile.Request{reconcileRequest}
		}
		return []reconcile.Request{}
	}

	var toClusterProxyRequestMapper handler.MapFunc = func(ctx context.Context, obj client.Object) []reconcile.Request {
		isClusterProxy, reconcileRequest := IsClusterProxy(ctx, r.clusterAPI.Client, obj)
		if isClusterProxy {
			return []reconcile.Request{reconcileRequest}
		}
		return []reconcile.Request{}
	}

	var toClusterIngressConfigRequestMapper handler.MapFunc = func(
		ctx context.Context,
		obj client.Object,
	) []reconcile.Request {
		isClusterIngressConfig, reconcileRequest := IsClusterIngressConfig(ctx, r.clusterAPI.Client, obj)
		if isClusterIngressConfig {
			return []reconcile.Request{reconcileRequest}
		}
		return []reconcile.Request{}
	}

	bld := ctrl.NewControllerManagedBy(mgr).
		For(&chev2.CheCluster{}).
		Owns(&corev1.Service{}).
		Owns(&corev1.Secret{}).
		Owns(&corev1.ConfigMap{}).
		Owns(&rbacv1.Role{}).
		Owns(&rbacv1.RoleBinding{}).
		Owns(&corev1.ServiceAccount{}).
		Owns(&appsv1.Deployment{}).
		Owns(&batchv1.CronJob{}).
		Owns(&networking.NetworkPolicy{}).
		Watches(&corev1.ConfigMap{},
			handler.EnqueueRequestsFromMapFunc(toTrustedBundleConfigMapRequestMapper),
		).
		Watches(&corev1.Secret{},
			handler.EnqueueRequestsFromMapFunc(toEclipseCheRelatedObjRequestMapper),
		).
		Watches(&corev1.ConfigMap{},
			handler.EnqueueRequestsFromMapFunc(toEclipseCheRelatedObjRequestMapper),
		).
		// Reconcile when the DevWorkspace Operator controller pod changes, e.g. on a DevWorkspace Operator update,
		// so that the image puller pre-pulls its current project clone image.
		Watches(&corev1.Pod{},
			handler.EnqueueRequestsFromMapFunc(toDevWorkspaceOperatorPodRequestMapper),
			builder.WithPredicates(devWorkspaceOperatorPodPredicates),
		).
		Watches(&rbacv1.ClusterRole{},
			handler.EnqueueRequestsFromMapFunc(toOperatorManagedClusterObjRequestMapper),
			builder.WithPredicates(operatorManagedClusterObjPredicates),
		).
		Watches(&rbacv1.ClusterRoleBinding{},
			handler.EnqueueRequestsFromMapFunc(toOperatorManagedClusterObjRequestMapper),
			builder.WithPredicates(operatorManagedClusterObjPredicates),
		)

	if infrastructure.IsOpenShift() {
		bld.Owns(&routev1.Route{})
		bld.Watches(&configv1.Proxy{},
			handler.EnqueueRequestsFromMapFunc(toClusterProxyRequestMapper),
		)
		// Reconcile when the cluster Ingress config changes (spec.appsDomain is mutable),
		// so that the autodetected workspace base domain is updated.
		bld.Watches(&configv1.Ingress{},
			handler.EnqueueRequestsFromMapFunc(toClusterIngressConfigRequestMapper),
			builder.WithPredicates(clusterIngressConfigPredicates),
		)
		bld.Watches(&securityv1.SecurityContextConstraints{},
			handler.EnqueueRequestsFromMapFunc(toOperatorManagedObjRequestMapper),
		)
	} else {
		bld.Owns(&networking.Ingress{})
	}

	if infrastructure.IsOpenShiftOAuthEnabled() {
		bld.Watches(&oauthv1.OAuthClient{},
			handler.EnqueueRequestsFromMapFunc(toOperatorManagedClusterObjRequestMapper),
			builder.WithPredicates(operatorManagedClusterObjPredicates),
		)
	}

	if infrastructure.IsConsoleLinkEnabled() {
		bld.Watches(&consolev1.ConsoleLink{},
			handler.EnqueueRequestsFromMapFunc(toOperatorManagedObjRequestMapper),
		)
	}

	if infrastructure.IsServiceMonitorEnabled() {
		bld.Owns(&monitoringv1.ServiceMonitor{})
	}

	if r.namespace != "" {
		bld = bld.WithEventFilter(inNamespaceOrDevWorkspaceOperatorPodEventFilter(r.namespace))
	}

	// Use controller.TypedOptions to allow to configure 2 controllers for same object being reconciled
	return bld.WithOptions(
		controller.TypedOptions[reconcile.Request]{
			SkipNameValidation: ptr.To(true),
			UsePriorityQueue:   ptr.To(false),
		}).Complete(r)
}

// Reconcile is part of the main kubernetes reconciliation loop which aims to
// move the current state of the cluster closer to the desired state.
//
// For more details, check Reconcile and its Result here:
// - https://pkg.go.dev/sigs.k8s.io/controller-runtime@v0.9.5/pkg/reconcile
func (r *CheClusterReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	_ = r.Log.WithValues("checluster", req.NamespacedName)

	cheCtx := &chetypes.CheContext{
		Context:    ctx,
		CheCluster: &chev2.CheCluster{},
		Proxy:      &cheproxy.Proxy{},
		ClusterAPI: r.clusterAPI,
	}

	err := r.clusterAPI.Client.Get(ctx, req.NamespacedName, cheCtx.CheCluster)
	if err != nil {
		if k8serrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		r.Log.Error(err, "Failed to get CheCluster")
		return ctrl.Result{}, err
	}

	// Ensure the CheCluster is not deleted until the operator
	// cleans up all related resources
	if cheCtx.CheCluster.DeletionTimestamp.IsZero() {
		if err := resources.CheCluster.AddFinalizer(cheCtx, constants.Finalizer); err != nil {
			return r.requeueOnConflict(err)
		}
	} else {
		cheCtx.CheCluster.Status.ChePhase = chev2.ClusterPhasePendingDeletion
		if err := resources.CheCluster.SyncStatus(cheCtx); err != nil {
			return r.requeueOnConflict(err)
		}
		if err := r.reconcilerManager.FinalizeAll(cheCtx); err != nil {
			return r.requeueOnConflict(err)
		}

		// Removes remaining finalizers, which prevent CheCluster from deletion
		if err := resources.CheCluster.RemoveAllFinalizers(cheCtx); err != nil {
			return r.requeueOnConflict(err)
		}

		return ctrl.Result{}, nil
	}

	// Resolve authentication configuration
	cheCtx.Authentication, err = ResolveAuthentication(cheCtx)
	if err != nil {
		r.Log.Error(err, "Error on resolving authentication")
		return ctrl.Result{}, err
	}

	result, done, recErr := r.reconcilerManager.ReconcileAll(cheCtx)
	if recErr != nil {
		if retryErr, ok := errors.AsType[*cheerrors.RetryError](recErr); ok {
			r.Log.Info("Reconcile failed with a retryable error, requeuing", "error", recErr.Error())

			cheCtx.CheCluster.Status.Reason = chev2.InstallOrUpdateRetrying
			cheCtx.CheCluster.Status.Message = retryErr.Message

			recErr = nil
			result = ctrl.Result{RequeueAfter: utils.ValueOrDef(retryErr.RequeueAfter, time.Second)}
		} else if notReadyErr, ok := errors.AsType[*cheerrors.NotReadyError](recErr); ok {
			r.Log.Info(notReadyErr.Error())

			// A resource being not ready is not a failure but a normal part of provisioning.
			// Error message or reason are not set

			// Clear previous error.
			cheCtx.CheCluster.Status.Reason = ""
			cheCtx.CheCluster.Status.Message = ""

			recErr = nil
			result = ctrl.Result{RequeueAfter: utils.ValueOrDef(notReadyErr.RequeueAfter, time.Second)}
		} else if k8serrors.IsConflict(recErr) {
			r.Log.Info("Reconcile failed with a conflict error, requeuing", "error", recErr.Error())

			// Conflicts are harmless and are normal part of provisioning.
			// Error message or reason are not set

			// Clear previous error.
			cheCtx.CheCluster.Status.Reason = ""
			cheCtx.CheCluster.Status.Message = ""

			recErr = nil
			result = ctrl.Result{RequeueAfter: time.Second}
		} else {
			cheCtx.CheCluster.Status.Reason = chev2.InstallOrUpdateFailed
			cheCtx.CheCluster.Status.Message = "Failed to reconcile CheCluster, the installation is not completed. Check logs for details."
		}

		if err := resources.CheCluster.SyncStatus(cheCtx); err != nil {
			r.Log.Error(err, "Failed to update CheCluster status")
		}

		return result, recErr
	}

	cheCtx.CheCluster.Status.Reason = ""
	cheCtx.CheCluster.Status.Message = ""
	if err := resources.CheCluster.SyncStatus(cheCtx); err != nil {
		return r.requeueOnConflict(err)
	}

	if done {
		r.Log.Info("Successfully reconciled.")
		return ctrl.Result{}, nil
	}

	return result, nil
}

// requeueOnConflict converts a conflict error into a short requeue,
// and passes any other error through unchanged.
func (r *CheClusterReconciler) requeueOnConflict(err error) (ctrl.Result, error) {
	if k8serrors.IsConflict(err) {
		r.Log.Info("Update conflict, requeuing", "error", err.Error())
		return ctrl.Result{RequeueAfter: time.Second}, nil
	}
	return ctrl.Result{}, err
}

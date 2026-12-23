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

package main

import (
	"context"
	"flag"
	"os"
	"time"

	dwInfrastructure "github.com/devfile/devworkspace-operator/pkg/infrastructure"
	"github.com/eclipse-che/che-operator/pkg/common/clusterapi"
	cheInfrastructure "github.com/eclipse-che/che-operator/pkg/common/infrastructure"
	defaults "github.com/eclipse-che/che-operator/pkg/common/operator-defaults"
	"github.com/eclipse-che/che-operator/pkg/provision/resources"
	oauthv1 "github.com/openshift/api/oauth/v1"
	userv1 "github.com/openshift/api/user/v1"
	monitoringv1 "github.com/prometheus-operator/prometheus-operator/pkg/apis/monitoring/v1"
	"sigs.k8s.io/controller-runtime/pkg/webhook"

	"github.com/eclipse-che/che-operator/controllers/namespacecache"
	workspaceconfig "github.com/eclipse-che/che-operator/controllers/workspaceconfig"

	"k8s.io/client-go/discovery"
	"k8s.io/client-go/rest"
	"sigs.k8s.io/controller-runtime/pkg/metrics/server"

	dwr "github.com/devfile/devworkspace-operator/controllers/controller/devworkspacerouting"

	"github.com/eclipse-che/che-operator/controllers/devworkspace/solver"
	"github.com/eclipse-che/che-operator/controllers/usernamespace"

	securityv1 "github.com/openshift/api/security/v1"

	dwoApi "github.com/devfile/devworkspace-operator/apis/controller/v1alpha1"
	"go.uber.org/zap/zapcore"

	"github.com/eclipse-che/che-operator/pkg/common/constants"
	"github.com/eclipse-che/che-operator/pkg/common/signal"

	// Import all Kubernetes client auth plugins (e.g. Azure, GCP, OIDC, etc.)
	// to ensure that exec-entrypoint and run can make use of them.
	_ "k8s.io/client-go/plugin/pkg/client/auth"

	"k8s.io/apimachinery/pkg/fields"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/selection"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/healthz"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"

	osruntime "runtime"

	"fmt"

	"github.com/go-logr/logr"
	configv1 "github.com/openshift/api/config/v1"
	consolev1 "github.com/openshift/api/console/v1"
	templatev1 "github.com/openshift/api/template/v1"

	checontroller "github.com/eclipse-che/che-operator/controllers/che"
	"github.com/eclipse-che/che-operator/pkg/deploy/tls"

	admissionregistrationv1 "k8s.io/api/admissionregistration/v1"
	utilruntime "k8s.io/apimachinery/pkg/util/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"

	operatorsv1 "github.com/operator-framework/api/pkg/operators/v1"
	operatorsv1alpha1 "github.com/operator-framework/api/pkg/operators/v1alpha1"
	packagesv1 "github.com/operator-framework/operator-lifecycle-manager/pkg/package-server/apis/operators/v1"

	kubernetesimagepullerv1alpha1 "github.com/che-incubator/kubernetes-image-puller-operator/api/v1alpha1"
	projectv1 "github.com/openshift/api/project/v1"
	routev1 "github.com/openshift/api/route/v1"
	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	rbacv1 "k8s.io/api/rbac/v1"

	chev1 "github.com/eclipse-che/che-operator/api/v1"
	chev2 "github.com/eclipse-che/che-operator/api/v2"
)

var (
	scheme               = runtime.NewScheme()
	setupLog             = ctrl.Log.WithName("setup")
	metricsAddr          string
	enableLeaderElection bool
	probeAddr            string

	leaseDuration = 40 * time.Second
	renewDeadline = 30 * time.Second
)

func init() {
	flag.StringVar(&metricsAddr, "metrics-bind-address", ":60000", "The address the metric endpoint binds to.")
	flag.StringVar(&probeAddr, "health-probe-bind-address", ":6789", "The address the probe endpoint binds to.")
	flag.BoolVar(&enableLeaderElection, "leader-elect", false,
		"Enable leader election for controller manager. "+
			"Enabling this will ensure there is only one active controller manager.")

	opts := zap.Options{
		Development: true,
		Level:       getLogLevel(),
	}
	opts.BindFlags(flag.CommandLine)
	flag.Parse()

	logger := zap.New(zap.UseFlagOptions(&opts))
	ctrl.SetLogger(logger)
}

func main() {
	config := ctrl.GetConfigOrDie()
	discoveryClient := discovery.NewDiscoveryClientForConfigOrDie(config)

	if err := cheInfrastructure.Initialize(discoveryClient); err != nil {
		setupLog.Error(err, "Failed to initialize infrastructure")
		os.Exit(1)
	}

	defaults.Initialize()

	if err := dwInfrastructure.Initialize(); err != nil {
		setupLog.Error(err, "Failed to initialize infrastructure")
		os.Exit(1)
	}

	printVersion(setupLog)
	registerSchemes()

	watchNamespace, err := getWatchNamespace()
	if err != nil {
		setupLog.Error(err, "unable to get WatchNamespace, the manager will watch and manage resources in all namespaces")
	}

	tlsCtx, cancelTLSFetch := context.WithTimeout(context.Background(), 30*time.Second)
	serverTLS, err := tls.BuildServerTLSOptions(tlsCtx, config, scheme, setupLog)
	cancelTLSFetch()
	if err != nil {
		setupLog.Error(err, "failed to build server TLS options")
		os.Exit(1)
	}

	if !cheInfrastructure.IsLeaderElectionEnabled() {
		setupLog.Info("Leader election disabled")
		enableLeaderElection = false
	}

	// Add the Dev Workspace API to the scheme
	if err := dwoApi.AddToScheme(scheme); err != nil {
		setupLog.Error(err, "Dev Workspace Operator is not installed")
		os.Exit(1)
	}

	cacheFunction, err := getCacheFunc()
	if err != nil {
		setupLog.Error(err, "failed to create cache function")
		os.Exit(1)
	}

	mgr, err := ctrl.NewManager(config, ctrl.Options{
		Scheme: scheme,
		Metrics: server.Options{
			BindAddress: metricsAddr,
			TLSOpts:     serverTLS.TLSOpts,
		},
		WebhookServer: webhook.NewServer(webhook.Options{
			Port:    9443,
			TLSOpts: serverTLS.TLSOpts,
		}),
		HealthProbeBindAddress:        probeAddr,
		LeaderElection:                enableLeaderElection,
		LeaderElectionID:              "e79b08a4.org.eclipse.che",
		LeaderElectionReleaseOnCancel: true,
		LeaseDuration:                 &leaseDuration,
		RenewDeadline:                 &renewDeadline,
		NewCache:                      cacheFunction,
		Client: client.Options{
			Cache: &client.CacheOptions{
				// KubernetesImagePuller CRD may be absent or installed after the operator starts, so it cannot
				// be added to the cache's ByObject selectors in getCacheFunc: cache.New resolves their REST
				// mappings at startup and would fail without the CRD.
				// Read it directly from the API server instead of starting an unfiltered cluster-wide informer.
				DisableFor: []client.Object{&kubernetesimagepullerv1alpha1.KubernetesImagePuller{}},
			},
		},

		// NOTE: We CANNOT limit the manager to a single namespace, because that would limit the
		// devworkspace routing reconciler to a single namespace, which would make it totally unusable.
		// Instead, if some controller wants to limit itself to single namespace, it can do it
		// for example using an event filter, as checontroller does.
		// Namespace:              watchNamespace,
	})
	if err != nil {
		setupLog.Error(err, "unable to start manager")
		os.Exit(1)
	}

	nonCachingClient, err := client.New(mgr.GetConfig(), client.Options{Scheme: scheme})
	if err != nil {
		setupLog.Error(err, "unable to initialize non cached client")
		os.Exit(1)
	}

	clusterapi.Initialize(mgr.GetClient(), nonCachingClient, discoveryClient, scheme)

	// Setup all Controllers
	cheReconciler := checontroller.NewReconciler(watchNamespace)
	if err = cheReconciler.SetupWithManager(mgr); err != nil {
		setupLog.Error(err, "unable to set up controller", "controller", "CheCluster")
		os.Exit(1)
	}

	routing := dwr.DevWorkspaceRoutingReconciler{
		Client:       mgr.GetClient(),
		Log:          ctrl.Log.WithName("controllers").WithName("DevWorkspaceRouting"),
		Scheme:       scheme,
		SolverGetter: solver.Getter(),
	}
	if err := routing.SetupWithManager(mgr); err != nil {
		setupLog.Error(err, "unable to set up controller", "controller", "DevWorkspaceRouting")
		os.Exit(1)
	}

	namespacecache := namespacecache.NewNamespaceCache(nonCachingClient)

	userNamespaceReconciler := usernamespace.NewCheUserNamespaceReconciler(namespacecache)
	if err = userNamespaceReconciler.SetupWithManager(mgr); err != nil {
		setupLog.Error(err, "unable to set up controller", "controller", "CheUserReconciler")
		os.Exit(1)
	}

	workspacesConfigReconciler := workspaceconfig.NewWorkspacesConfigReconciler(namespacecache)
	if err = workspacesConfigReconciler.SetupWithManager(mgr); err != nil {
		setupLog.Error(err, "unable to set up controller", "controller", "WorkspacesConfigReconciler")
		os.Exit(1)
	}

	terminationPeriod := int64(20)
	namespace, err := cheInfrastructure.GetOperatorNamespace()
	if err == nil {
		terminationPeriod = signal.GetTerminationGracePeriodSeconds(mgr.GetAPIReader(), namespace)
	}
	ctx, onCancel := context.WithCancel(signal.SetupSignalHandler(terminationPeriod))
	defer onCancel()

	if cheInfrastructure.IsOpenShift() {
		if err := tls.RegisterSecurityProfileWatcher(mgr, serverTLS, onCancel, setupLog); err != nil {
			setupLog.Error(err, "unable to set up TLS security profile watcher")
			os.Exit(1)
		}
	}

	if os.Getenv("ENABLE_WEBHOOKS") != "false" {
		if err = chev2.SetupWebhookWithManager(mgr); err != nil {
			setupLog.Error(err, "unable to create webhook", "webhook", "CheCluster")
			os.Exit(1)
		}
	}

	// +kubebuilder:scaffold:builder
	if err := mgr.AddHealthzCheck("healthz", healthz.Ping); err != nil {
		setupLog.Error(err, "unable to set up health check")
		os.Exit(1)
	}
	if err := mgr.AddReadyzCheck("readyz", healthz.Ping); err != nil {
		setupLog.Error(err, "unable to set up ready check")
		os.Exit(1)
	}

	// Start the Cmd
	setupLog.Info("starting manager")
	if err := mgr.Start(ctx); err != nil {
		setupLog.Error(err, "problem running manager")
		os.Exit(1)
	}
}

// watch k8s objects with labels `app.kubernetes.io/part-of=che.eclipse.org`
func getCacheFunc() (cache.NewCacheFunc, error) {
	partOfEclipseChe := labels.SelectorFromSet(map[string]string{constants.KubernetesPartOfLabelKey: constants.CheEclipseOrg})

	partOfCheOrDWO, err := labels.NewRequirement(
		constants.KubernetesPartOfLabelKey,
		selection.In,
		[]string{constants.CheEclipseOrg, constants.DWOKubernetesPartOfLabelValue},
	)
	if err != nil {
		return nil, err
	}

	selectors := map[client.Object]cache.ByObject{
		&appsv1.Deployment{}: {
			Label: partOfEclipseChe,
		},
		&corev1.Pod{}: {
			Label: labels.NewSelector().Add(*partOfCheOrDWO),
		},
		&batchv1.Job{}: {
			Label: partOfEclipseChe,
		},
		&corev1.Service{}: {
			Label: partOfEclipseChe,
		},
		&networkingv1.Ingress{}: {
			Label: partOfEclipseChe,
		},
		&networkingv1.NetworkPolicy{}: {
			Label: partOfEclipseChe,
		},
		&corev1.ConfigMap{}: {
			Label: partOfEclipseChe,
		},
		&corev1.Secret{}: {
			Label: partOfEclipseChe,
		},
		&corev1.ServiceAccount{}: {
			Label: partOfEclipseChe,
		},
		&rbacv1.Role{}: {
			Label: partOfEclipseChe,
		},
		&rbacv1.RoleBinding{}: {
			Label: partOfEclipseChe,
		},
		&rbacv1.ClusterRole{}: {
			Label: partOfEclipseChe,
		},
		&rbacv1.ClusterRoleBinding{}: {
			Label: partOfEclipseChe,
		},
		&corev1.PersistentVolumeClaim{}: {
			Label: partOfEclipseChe,
		},
		&corev1.LimitRange{}: {
			Label: partOfEclipseChe,
		},
		&corev1.ResourceQuota{}: {
			Label: partOfEclipseChe,
		},
	}

	if cheInfrastructure.IsOpenShift() {
		selectors[&routev1.Route{}] = cache.ByObject{Label: partOfEclipseChe}
		selectors[&templatev1.Template{}] = cache.ByObject{Label: partOfEclipseChe}
		selectors[&consolev1.ConsoleLink{}] = cache.ByObject{Label: partOfEclipseChe}
		selectors[&securityv1.SecurityContextConstraints{}] = cache.ByObject{Label: partOfEclipseChe}
		selectors[&configv1.Proxy{}] = cache.ByObject{
			Field: fields.OneTermEqualSelector("metadata.name", resources.ProxyResourceName),
		}
		selectors[&configv1.Console{}] = cache.ByObject{
			Field: fields.OneTermEqualSelector("metadata.name", resources.ConsoleResourceName),
		}
		selectors[&configv1.Ingress{}] = cache.ByObject{
			Field: fields.OneTermEqualSelector("metadata.name", resources.IngressConfigResourceName),
		}
	}

	if cheInfrastructure.IsConsoleLinkEnabled() {
		selectors[&consolev1.ConsoleLink{}] = cache.ByObject{Label: partOfEclipseChe}
	}

	if cheInfrastructure.IsServiceMonitorEnabled() {
		selectors[&monitoringv1.ServiceMonitor{}] = cache.ByObject{Label: partOfEclipseChe}
	}

	if cheInfrastructure.IsOpenShiftOAuthEnabled() {
		selectors[&oauthv1.OAuthClient{}] = cache.ByObject{Label: partOfEclipseChe}
	}

	return func(config *rest.Config, opts cache.Options) (cache.Cache, error) {
		opts.ByObject = selectors
		return cache.New(config, opts)
	}, nil
}

// getWatchNamespace returns the Namespace the operator should be watching for changes
func getWatchNamespace() (string, error) {
	// WatchNamespaceEnvVar is the constant for env variable WATCH_NAMESPACE
	// which specifies the Namespace to watch.
	// An empty value means the operator is running with cluster scope.
	var watchNamespaceEnvVar = "WATCH_NAMESPACE"

	ns, found := os.LookupEnv(watchNamespaceEnvVar)
	if !found {
		return "", fmt.Errorf("%s must be set", watchNamespaceEnvVar)
	}

	return ns, nil
}

func getLogLevel() zapcore.Level {
	switch logLevel, _ := os.LookupEnv("LOG_LEVEL"); logLevel {
	case zapcore.DebugLevel.String():
		return zapcore.DebugLevel
	case zapcore.InfoLevel.String():
		return zapcore.InfoLevel
	case zapcore.WarnLevel.String():
		return zapcore.WarnLevel
	case zapcore.ErrorLevel.String():
		return zapcore.ErrorLevel
	case zapcore.PanicLevel.String():
		return zapcore.PanicLevel
	default:
		return zapcore.InfoLevel
	}
}

func printVersion(logger logr.Logger) {
	logger.Info("Binary info ", "Go version", osruntime.Version())
	logger.Info("Binary info ", "OS", osruntime.GOOS, "Arch", osruntime.GOARCH)
	logger.Info("Address ", "Metrics", metricsAddr)
	logger.Info("Address ", "Probe", probeAddr)

	infra := "Kubernetes"
	if cheInfrastructure.IsOpenShift() {
		infra = "OpenShift"
	}
	logger.Info("Operator is running on ", "Infrastructure", infra)
}

func registerSchemes() {
	utilruntime.Must(chev1.AddToScheme(scheme))
	utilruntime.Must(chev2.AddToScheme(scheme))

	utilruntime.Must(clientgoscheme.AddToScheme(scheme))
	utilruntime.Must(admissionregistrationv1.AddToScheme(scheme))
	utilruntime.Must(rbacv1.AddToScheme(scheme))

	utilruntime.Must(kubernetesimagepullerv1alpha1.AddToScheme(scheme))
	utilruntime.Must(packagesv1.AddToScheme(scheme))
	utilruntime.Must(operatorsv1alpha1.AddToScheme(scheme))
	utilruntime.Must(operatorsv1.AddToScheme(scheme))
	utilruntime.Must(corev1.AddToScheme(scheme))

	if cheInfrastructure.IsOpenShift() {
		utilruntime.Must(routev1.Install(scheme))
		utilruntime.Must(configv1.Install(scheme))
		utilruntime.Must(consolev1.Install(scheme))
		utilruntime.Must(projectv1.Install(scheme))
		utilruntime.Must(securityv1.Install(scheme))
		utilruntime.Must(templatev1.Install(scheme))
	}

	if cheInfrastructure.IsServiceMonitorEnabled() {
		utilruntime.Must(monitoringv1.AddToScheme(scheme))
	}

	// User and OAuthClient API are disabled in case of external IDP
	// Check API before adding to the scheme
	if cheInfrastructure.IsOpenShiftOAuthEnabled() {
		utilruntime.Must(userv1.Install(scheme))
		utilruntime.Must(oauthv1.Install(scheme))
	}
}

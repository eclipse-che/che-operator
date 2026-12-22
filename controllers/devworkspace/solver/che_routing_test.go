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

package solver

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	dwo "github.com/devfile/devworkspace-operator/apis/controller/v1alpha1"
	"github.com/devfile/devworkspace-operator/controllers/controller/devworkspacerouting/solvers"
	"github.com/eclipse-che/che-operator/pkg/common/test"
	"github.com/stretchr/testify/assert"

	dwCommon "github.com/devfile/devworkspace-operator/pkg/common"
	dwConstants "github.com/devfile/devworkspace-operator/pkg/constants"
	chev2 "github.com/eclipse-che/che-operator/api/v2"
	"github.com/eclipse-che/che-operator/pkg/common/constants"
	"github.com/eclipse-che/che-operator/pkg/common/infrastructure"
	"github.com/eclipse-che/che-operator/pkg/deploy/gateway"
	corev1 "k8s.io/api/core/v1"
	apiext "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/yaml"
)

var (
	devfileEndpointAnnotations = map[string]string{"annotation-1": "value-1", "annotation-2": "value-2"}
)

func getSpecObjectsForManager(t *testing.T, mgr *chev2.CheCluster, routing *dwo.DevWorkspaceRouting, additionalInitialObjects ...client.Object) (client.Client, solvers.RoutingSolver, solvers.RoutingObjects) {
	cl, scheme, solver := getSolverForManager(t, mgr, routing, additionalInitialObjects...)
	meta := solvers.DevWorkspaceMetadata{
		DevWorkspaceId:         routing.Spec.DevWorkspaceId,
		DevWorkspaceName:       routing.OwnerReferences[0].Name,
		DevWorkspaceRoutingUID: routing.UID,
		Namespace:              routing.GetNamespace(),
		PodSelector:            routing.Spec.PodSelector,
	}

	objs, err := solver.GetSpecObjects(context.Background(), routing, meta)
	if err != nil {
		t.Fatal(err)
	}

	// set owner references for the routing objects
	for idx := range objs.Services {
		err := controllerutil.SetControllerReference(routing, &objs.Services[idx], scheme)
		if err != nil {
			t.Fatal(err)
		}
	}
	for idx := range objs.Ingresses {
		err := controllerutil.SetControllerReference(routing, &objs.Ingresses[idx], scheme)
		if err != nil {
			t.Fatal(err)
		}
	}
	for idx := range objs.Routes {
		err := controllerutil.SetControllerReference(routing, &objs.Routes[idx], scheme)
		if err != nil {
			t.Fatal(err)
		}
	}

	return cl, solver, objs
}

func getSolverForManager(t *testing.T, mgr *chev2.CheCluster, routing *dwo.DevWorkspaceRouting, additionalInitialObjects ...client.Object) (client.Client, *runtime.Scheme, solvers.RoutingSolver) {
	t.Helper()
	cheCtx := test.NewCtxBuilder().WithCheCluster(mgr).WithObjects(routing).WithObjects(additionalInitialObjects...).Build()
	scheme := cheCtx.ClusterAPI.Scheme
	cl := cheCtx.ClusterAPI.Client

	solver, err := Getter(scheme).GetSolver(cl, "che")
	if err != nil {
		t.Fatal(err)
	}

	return cl, scheme, solver
}

func getSpecObjects(t *testing.T, routing *dwo.DevWorkspaceRouting) (client.Client, solvers.RoutingSolver, solvers.RoutingObjects) {
	return getSpecObjectsForManager(t, &chev2.CheCluster{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "che",
			Namespace: "ns",
		},
		Spec: chev2.CheClusterSpec{
			Networking: chev2.CheClusterSpecNetworking{
				Domain:   "down.on.earth",
				Hostname: "over.the.rainbow",
			},
		},
	}, routing, userProfileSecret("username"))
}

type serviceGetErrorClient struct {
	client.Client
	serviceName string
	err         error
}

func (c serviceGetErrorClient) Get(ctx context.Context, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
	if _, isService := obj.(*corev1.Service); isService && key.Name == c.serviceName {
		return c.err
	}
	return c.Client.Get(ctx, key, obj, opts...)
}

func getSpecObjectsResult(t *testing.T, routing *dwo.DevWorkspaceRouting, existingObjects []client.Object, getErr error) (client.Client, solvers.RoutingObjects, error) {
	t.Helper()
	cl, _, routingSolver := getSolverForManager(t, &chev2.CheCluster{
		ObjectMeta: metav1.ObjectMeta{Name: "che", Namespace: "ns"},
		Spec:       chev2.CheClusterSpec{Networking: chev2.CheClusterSpecNetworking{Domain: "down.on.earth", Hostname: "over.the.rainbow"}},
	}, routing, append([]client.Object{userProfileSecret("username")}, existingObjects...)...)
	if getErr != nil {
		discoverable := routing.Spec.Endpoints["m1"][0]
		routingSolver.(*CheRoutingSolver).client = serviceGetErrorClient{
			Client:      cl,
			serviceName: dwCommon.EndpointName(discoverable.Name),
			err:         getErr,
		}
	}
	meta := solvers.DevWorkspaceMetadata{
		DevWorkspaceId:         routing.Spec.DevWorkspaceId,
		DevWorkspaceName:       routing.OwnerReferences[0].Name,
		DevWorkspaceRoutingUID: routing.UID,
		Namespace:              routing.Namespace,
		PodSelector:            routing.Spec.PodSelector,
	}
	objs, err := routingSolver.GetSpecObjects(context.Background(), routing, meta)
	return cl, objs, err
}

func assertNoPartialRoutingObjects(t *testing.T, cl client.Client, objs solvers.RoutingObjects) {
	t.Helper()
	assert.Equal(t, solvers.RoutingObjects{}, objs)
	configMaps := &corev1.ConfigMapList{}
	assert.NoError(t, cl.List(context.Background(), configMaps))
	assert.Empty(t, configMaps.Items, "failed routing generation must not create gateway ConfigMaps")
}

func TestGetSpecObjectsReturnsDiscoverableServiceErrors(t *testing.T) {
	infrastructure.InitializeForTesting(infrastructure.Kubernetes)

	t.Run("foreign Service conflict", func(t *testing.T) {
		routing := discoverableEndpointDevWorkspaceRouting()
		original := &corev1.Service{
			ObjectMeta: metav1.ObjectMeta{
				Name:      dwCommon.EndpointName("e1"),
				Namespace: routing.Namespace,
				Labels: map[string]string{
					dwConstants.DevWorkspaceIDLabel:   "another-workspace-id",
					dwConstants.DevWorkspaceNameLabel: "another-workspace",
				},
			},
			Spec: corev1.ServiceSpec{
				Type:     corev1.ServiceTypeLoadBalancer,
				Selector: map[string]string{"owner": "another-workspace"},
				Ports:    []corev1.ServicePort{{Name: "foreign", Port: 1234}},
			},
		}
		cl, objs, err := getSpecObjectsResult(t, routing, []client.Object{original}, nil)
		var conflict *solvers.ServiceConflictError
		assert.ErrorAs(t, err, &conflict)
		if conflict != nil {
			assert.Equal(t, "e1", conflict.EndpointName)
		}
		assertNoPartialRoutingObjects(t, cl, objs)

		got := &corev1.Service{}
		if !assert.NoError(t, cl.Get(context.Background(), client.ObjectKeyFromObject(original), got)) {
			return
		}
		assert.Equal(t, original, got)
	})

	t.Run("duplicate endpoint Service names", func(t *testing.T) {
		routing := discoverableEndpointDevWorkspaceRouting()
		routing.Spec.Endpoints = map[string]dwo.EndpointList{
			"m1": {{Name: "same--endpoint", TargetPort: 8080, Exposure: dwo.PublicEndpointExposure, Attributes: dwo.Attributes{string(dwo.DiscoverableAttribute): apiext.JSON{Raw: []byte(`"true"`)}}}},
			"m2": {{Name: "same-endpoint", TargetPort: 8081, Exposure: dwo.PublicEndpointExposure, Attributes: dwo.Attributes{string(dwo.DiscoverableAttribute): apiext.JSON{Raw: []byte(`"true"`)}}}},
		}
		cl, objs, err := getSpecObjectsResult(t, routing, nil, nil)
		var duplicate *solvers.DuplicateEndpointError
		assert.ErrorAs(t, err, &duplicate)
		if duplicate != nil {
			assert.Contains(t, []string{"same--endpoint", "same-endpoint"}, duplicate.EndpointName)
		}
		assertNoPartialRoutingObjects(t, cl, objs)
	})

	t.Run("reserved aggregate Service name", func(t *testing.T) {
		routing := discoverableEndpointDevWorkspaceRouting()
		routing.Spec.Endpoints = map[string]dwo.EndpointList{
			"m1": {{Name: dwCommon.ServiceName(routing.Spec.DevWorkspaceId), TargetPort: 8080, Exposure: dwo.PublicEndpointExposure, Attributes: dwo.Attributes{string(dwo.DiscoverableAttribute): apiext.JSON{Raw: []byte(`"true"`)}}}},
		}
		cl, objs, err := getSpecObjectsResult(t, routing, nil, nil)
		var invalid *solvers.RoutingInvalid
		assert.ErrorAs(t, err, &invalid)
		assertNoPartialRoutingObjects(t, cl, objs)
	})

	t.Run("Service Get error keeps its cause", func(t *testing.T) {
		routing := discoverableEndpointDevWorkspaceRouting()
		cause := errors.New("injected Service read failure")
		cl, objs, err := getSpecObjectsResult(t, routing, nil, cause)
		if !assert.ErrorIs(t, err, cause) {
			return
		}
		assert.Contains(t, err.Error(), "failed to generate discoverable Services for DevWorkspaceRouting ws/routing")
		assertNoPartialRoutingObjects(t, cl, objs)
	})
}

func TestDiscoverableServiceRoutingTargets(t *testing.T) {
	for _, tc := range []struct {
		name  string
		infra infrastructure.Type
	}{
		{name: "Ingress", infra: infrastructure.Kubernetes},
		{name: "Route", infra: infrastructure.OpenShiftV4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			infrastructure.InitializeForTesting(tc.infra)
			routing := discoverableEndpointDevWorkspaceRouting()
			endpoints := routing.Spec.Endpoints["m1"]
			routing.Spec.Endpoints["m1"] = dwo.EndpointList{endpoints[0], endpoints[2]}
			_, _, objs := getSpecObjects(t, routing)

			assert.Len(t, objs.Services, 2)
			discoverableService := getEndpointService(&objs, endpoints[0])
			assert.NotNil(t, discoverableService)
			if discoverableService != nil {
				assert.Equal(t, int32(endpoints[0].TargetPort), discoverableService.Spec.Ports[0].Port)
			}
			assert.NotNil(t, getCommonService(&objs, routing.Spec.DevWorkspaceId))

			for _, endpoint := range routing.Spec.Endpoints["m1"] {
				expectedServiceName := dwCommon.ServiceName(routing.Spec.DevWorkspaceId)
				if endpoint.Name == endpoints[0].Name {
					expectedServiceName = dwCommon.EndpointName(endpoint.Name)
				}
				if tc.infra == infrastructure.OpenShiftV4 {
					route := findRouteForEndpoint("m1", endpoint, &objs, routing.Spec.DevWorkspaceId)
					if assert.NotNil(t, route, "Route missing for endpoint %s", endpoint.Name) {
						assert.Equal(t, expectedServiceName, route.Spec.To.Name)
						assert.Equal(t, endpoint.TargetPort, route.Spec.Port.TargetPort.IntValue())
					}
				} else {
					ingress := findIngressForEndpoint("m1", endpoint, &objs)
					if assert.NotNil(t, ingress, "Ingress missing for endpoint %s", endpoint.Name) {
						backend := ingress.Spec.Rules[0].HTTP.Paths[0].Backend.Service
						assert.Equal(t, expectedServiceName, backend.Name)
						assert.Equal(t, endpoint.TargetPort, int(backend.Port.Number))
					}
				}
			}
		})
	}
}

func subdomainDevWorkspaceRouting() *dwo.DevWorkspaceRouting {
	return &dwo.DevWorkspaceRouting{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "routing",
			Namespace: "ws",
			OwnerReferences: []metav1.OwnerReference{
				{
					APIVersion: "workspace.devfile.io/v1alpha2",
					Kind:       "DevWorkspace",
					Name:       "my-workspace",
					UID:        "uid",
				},
			},
		},
		Spec: dwo.DevWorkspaceRoutingSpec{
			DevWorkspaceId: "wsid",
			RoutingClass:   "che",
			Endpoints: map[string]dwo.EndpointList{
				"m1": {
					{
						Name:       "e1",
						TargetPort: 9999,
						Exposure:   dwo.PublicEndpointExposure,
						Protocol:   "https",
						Path:       "/1/",
					},
					{
						Name:       "e2",
						TargetPort: 9999,
						Exposure:   dwo.PublicEndpointExposure,
						Protocol:   "http",
						Path:       "/2.js",
						Secure:     true,
					},
					{
						Name:       "e3",
						TargetPort: 9999,
						Exposure:   dwo.PublicEndpointExposure,
					},
				},
			},
		},
	}
}

func endpointAnnotationDevWorkspaceRouting() *dwo.DevWorkspaceRouting {
	return &dwo.DevWorkspaceRouting{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "routing",
			Namespace: "ws",
			OwnerReferences: []metav1.OwnerReference{
				{
					APIVersion: "workspace.devfile.io/v1alpha2",
					Kind:       "DevWorkspace",
					Name:       "my-workspace",
					UID:        "uid",
				},
			},
		},
		Spec: dwo.DevWorkspaceRoutingSpec{
			DevWorkspaceId: "wsid",
			RoutingClass:   "che",
			Endpoints: map[string]dwo.EndpointList{
				"m1": {
					{
						Name:        "e1",
						TargetPort:  9999,
						Exposure:    dwo.PublicEndpointExposure,
						Protocol:    "https",
						Path:        "/1/",
						Annotations: devfileEndpointAnnotations,
					},
					{
						Name:        "e2",
						TargetPort:  9999,
						Exposure:    dwo.PublicEndpointExposure,
						Protocol:    "http",
						Path:        "/2.js",
						Secure:      true,
						Annotations: devfileEndpointAnnotations,
					},
					{
						Name:        "e3",
						TargetPort:  9999,
						Exposure:    dwo.PublicEndpointExposure,
						Annotations: devfileEndpointAnnotations,
					},
				},
			},
		},
	}
}

func discoverableEndpointDevWorkspaceRouting() *dwo.DevWorkspaceRouting {
	return &dwo.DevWorkspaceRouting{
		ObjectMeta: metav1.ObjectMeta{
			UID:       "routing-uid",
			Name:      "routing",
			Namespace: "ws",
			OwnerReferences: []metav1.OwnerReference{
				{
					APIVersion: "workspace.devfile.io/v1alpha2",
					Kind:       "DevWorkspace",
					Name:       "my-workspace",
					UID:        "uid",
				},
			},
		},
		Spec: dwo.DevWorkspaceRoutingSpec{
			DevWorkspaceId: "wsid",
			RoutingClass:   "che",
			Endpoints: map[string]dwo.EndpointList{
				"m1": {
					{
						Name:       "e1",
						TargetPort: 8080,
						Exposure:   dwo.PublicEndpointExposure,
						Protocol:   "http",
						Path:       "/1/",
						Attributes: dwo.Attributes{
							string(dwo.DiscoverableAttribute): apiext.JSON{Raw: []byte("\"true\"")},
						},
					},
					{
						Name:       "e2",
						TargetPort: 9999,
						Exposure:   dwo.PublicEndpointExposure,
						Protocol:   "https",
						Path:       "/2.js",
						Secure:     true,
						Attributes: dwo.Attributes{
							string(dwo.DiscoverableAttribute): apiext.JSON{Raw: []byte("\"true\"")},
						},
					},
					{
						Name:       "e3",
						TargetPort: 9999,
						Exposure:   dwo.PublicEndpointExposure,
						Protocol:   "https",
						Path:       "/3.js",
						Secure:     true,
					},
				},
			},
		},
	}
}

func relocatableDevWorkspaceRouting() *dwo.DevWorkspaceRouting {
	return &dwo.DevWorkspaceRouting{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "routing",
			Namespace: "ws",
			OwnerReferences: []metav1.OwnerReference{
				{
					APIVersion: "workspace.devfile.io/v1alpha2",
					Kind:       "DevWorkspace",
					Name:       "my-workspace",
					UID:        "uid",
				},
			},
		},
		Spec: dwo.DevWorkspaceRoutingSpec{
			DevWorkspaceId: "wsid",
			RoutingClass:   "che",
			Endpoints: map[string]dwo.EndpointList{
				"m1": {
					{
						Name:       "e1",
						TargetPort: 9999,
						Exposure:   dwo.PublicEndpointExposure,
						Protocol:   "https",
						Path:       "/1/",
						Attributes: dwo.Attributes{
							urlRewriteSupportedEndpointAttributeName: apiext.JSON{Raw: []byte("\"true\"")},
							string(dwo.TypeEndpointAttribute):        apiext.JSON{Raw: []byte("\"main\"")},
						},
					},
					{
						Name:       "e2",
						TargetPort: 9999,
						Exposure:   dwo.PublicEndpointExposure,
						Protocol:   "http",
						Path:       "/2.js",
						Secure:     true,
						Attributes: dwo.Attributes{
							urlRewriteSupportedEndpointAttributeName: apiext.JSON{Raw: []byte("\"true\"")},
						},
					},
					{
						Name:       "e3",
						TargetPort: 9999,
						Exposure:   dwo.PublicEndpointExposure,
						Attributes: dwo.Attributes{
							urlRewriteSupportedEndpointAttributeName: apiext.JSON{Raw: []byte("\"true\"")},
						},
					},
				},
			},
		},
	}
}

func userProfileSecret(username string) *corev1.Secret {
	return &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "user-profile",
			Namespace: "ws",
		},
		Data: map[string][]byte{
			"name": []byte(username),
		},
	}
}

func TestCreateRelocatedObjectsK8S(t *testing.T) {
	infrastructure.InitializeForTesting(infrastructure.Kubernetes)
	cl, _, objs := getSpecObjects(t, relocatableDevWorkspaceRouting())

	t.Run("noIngresses", func(t *testing.T) {
		if len(objs.Ingresses) != 0 {
			t.Error()
		}
	})

	t.Run("noRoutes", func(t *testing.T) {
		if len(objs.Routes) != 0 {
			t.Error()
		}
	})

	t.Run("testPodAdditions", func(t *testing.T) {
		if len(objs.PodAdditions.Containers) != 1 || objs.PodAdditions.Containers[0].Name != wsGatewayName {
			t.Error("expected Container pod addition with Workspace Gateway. Got ", objs.PodAdditions)
		}
		if len(objs.PodAdditions.Volumes) != 1 || objs.PodAdditions.Volumes[0].Name != wsGatewayName {
			t.Error("expected Volume pod addition for workspace gateway. Got ", objs.PodAdditions)
		}

		if objs.PodAdditions.Containers[0].Resources.Requests.Memory() == nil {
			t.Error("expected addition pod Container Memory request to be set")
		}
		if objs.PodAdditions.Containers[0].Resources.Requests.Cpu() == nil {
			t.Error("expected addition po Container CPU request to be set")
		}

		if objs.PodAdditions.Containers[0].Resources.Limits.Memory() == nil {
			t.Error("expected addition po Container Memory limit to be set")
		}

		if objs.PodAdditions.Containers[0].Resources.Limits.Cpu() == nil {
			t.Error("expected addition po Container CPU limit to be set")
		}
	})

	for i := range objs.Services {
		t.Run(fmt.Sprintf("service-%d", i), func(t *testing.T) {
			svc := &objs.Services[i]
			if svc.Labels[dwConstants.DevWorkspaceIDLabel] != "wsid" {
				t.Errorf("The workspace ID should be recorded in the service labels")
			}
		})
	}

	t.Run("traefikConfig", func(t *testing.T) {
		cms := &corev1.ConfigMapList{}
		_ = cl.List(context.TODO(), cms)

		assert.Len(t, cms.Items, 2)

		var workspaceMainCfg *corev1.ConfigMap
		var workspaceCfg *corev1.ConfigMap
		for _, cfg := range cms.Items {
			if cfg.Name == "wsid-route" && cfg.Namespace == "ns" {
				workspaceMainCfg = cfg.DeepCopy()
			}
			if cfg.Name == "wsid-route" && cfg.Namespace == "ws" {
				workspaceCfg = cfg.DeepCopy()
			}
		}

		assert.NotNil(t, workspaceMainCfg)

		traefikMainWorkspaceConfig := workspaceMainCfg.Data["wsid.yml"]
		assert.NotEmpty(t, traefikMainWorkspaceConfig)

		traefikWorkspaceConfig := workspaceCfg.Data["workspace.yml"]
		assert.NotEmpty(t, traefikWorkspaceConfig)

		workspaceConfig := gateway.TraefikConfig{}
		assert.NoError(t, yaml.Unmarshal([]byte(traefikWorkspaceConfig), &workspaceConfig))
		assert.Len(t, workspaceConfig.HTTP.Routers, 2)

		wsid := "wsid-m1-9999"
		assert.Contains(t, workspaceConfig.HTTP.Routers, wsid)
		assert.Len(t, workspaceConfig.HTTP.Routers[wsid].Middlewares, 2)
		assert.Len(t, workspaceConfig.HTTP.Middlewares, 3)

		mwares := []string{wsid + gateway.StripPrefixMiddlewareSuffix}
		for _, mware := range mwares {
			assert.Contains(t, workspaceConfig.HTTP.Middlewares, mware)
			found := false
			for _, r := range workspaceConfig.HTTP.Routers[wsid].Middlewares {
				if r == mware {
					found = true
				}
			}
			assert.True(t, found)
		}

		workspaceMainConfig := gateway.TraefikConfig{}
		assert.NoError(t, yaml.Unmarshal([]byte(traefikMainWorkspaceConfig), &workspaceMainConfig))
		assert.Len(t, workspaceMainConfig.HTTP.Middlewares, 5)

		wsid = "wsid"
		mwares = []string{
			wsid + gateway.AuthMiddlewareSuffix,
			wsid + gateway.StripPrefixMiddlewareSuffix,
			wsid + gateway.HeadersMiddlewareSuffix,
			wsid + gateway.ErrorsMiddlewareSuffix,
			wsid + gateway.RetryMiddlewareSuffix}
		for _, mware := range mwares {
			assert.Contains(t, workspaceMainConfig.HTTP.Middlewares, mware)

			found := false
			for _, r := range workspaceMainConfig.HTTP.Routers[wsid].Middlewares {
				if r == mware {
					found = true
				}
			}
			assert.Truef(t, found, "traefik config route doesn't set middleware '%s'", mware)
		}

		t.Run("testEndpointInMainWorkspaceRoute", func(t *testing.T) {
			assert.Contains(t, workspaceMainConfig.HTTP.Routers, wsid)
			assert.Equal(t, workspaceMainConfig.HTTP.Routers[wsid].Service, wsid)
			assert.Equal(t, workspaceMainConfig.HTTP.Routers[wsid].Rule, "PathPrefix(`/username/my-workspace`)")
		})

		t.Run("testServerTransportInMainWorkspaceRoute", func(t *testing.T) {
			serverTransportName := wsid

			assert.Len(t, workspaceMainConfig.HTTP.ServersTransports, 1)
			assert.Contains(t, workspaceMainConfig.HTTP.ServersTransports, serverTransportName)

			assert.Len(t, workspaceMainConfig.HTTP.Services, 1)
			assert.Contains(t, workspaceMainConfig.HTTP.Services, wsid)
			assert.Equal(t, workspaceMainConfig.HTTP.Services[wsid].LoadBalancer.ServersTransport, serverTransportName)
		})

		t.Run("testHealthzEndpointInMainWorkspaceRoute", func(t *testing.T) {
			healthzName := "wsid-9999-healthz"
			assert.Contains(t, workspaceMainConfig.HTTP.Routers, healthzName)
			assert.Equal(t, workspaceMainConfig.HTTP.Routers[healthzName].Service, wsid)
			assert.Equal(t, workspaceMainConfig.HTTP.Routers[healthzName].Rule, "Path(`/username/my-workspace/9999/healthz`)")
			assert.NotContains(t, workspaceMainConfig.HTTP.Routers[healthzName].Middlewares, "wsid"+gateway.AuthMiddlewareSuffix)
			assert.Contains(t, workspaceMainConfig.HTTP.Routers[healthzName].Middlewares, "wsid"+gateway.StripPrefixMiddlewareSuffix)
			assert.NotContains(t, workspaceMainConfig.HTTP.Routers[healthzName].Middlewares, "wsid"+gateway.HeaderRewriteMiddlewareSuffix)
		})

		t.Run("testHealthzEndpointInWorkspaceRoute", func(t *testing.T) {
			healthzName := "wsid-m1-9999-healthz"
			assert.Contains(t, workspaceConfig.HTTP.Routers, healthzName)
			assert.Equal(t, workspaceConfig.HTTP.Routers[healthzName].Service, healthzName)
			assert.Equal(t, workspaceConfig.HTTP.Routers[healthzName].Rule, "Path(`/9999/healthz`)")
			assert.NotContains(t, workspaceConfig.HTTP.Routers[healthzName].Middlewares, healthzName+gateway.AuthMiddlewareSuffix)
			assert.Contains(t, workspaceConfig.HTTP.Routers[healthzName].Middlewares, healthzName+gateway.StripPrefixMiddlewareSuffix)
		})

	})
}

func TestCreateRelocatedObjectsK8SLegacy(t *testing.T) {
	infrastructure.InitializeForTesting(infrastructure.Kubernetes)

	cl, _, objs := getSpecObjectsForManager(t, &chev2.CheCluster{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "che",
			Namespace: "ns",
		},
		Spec: chev2.CheClusterSpec{
			Networking: chev2.CheClusterSpecNetworking{
				Domain:   "down.on.earth",
				Hostname: "over.the.rainbow",
			},
		},
	}, relocatableDevWorkspaceRouting())

	t.Run("noIngresses", func(t *testing.T) {
		if len(objs.Ingresses) != 0 {
			t.Error()
		}
	})

	t.Run("noRoutes", func(t *testing.T) {
		if len(objs.Routes) != 0 {
			t.Error()
		}
	})

	t.Run("traefikConfig", func(t *testing.T) {
		cms := &corev1.ConfigMapList{}
		_ = cl.List(context.TODO(), cms)

		assert.Len(t, cms.Items, 2)

		var workspaceMainCfg *corev1.ConfigMap
		var workspaceCfg *corev1.ConfigMap
		for _, cfg := range cms.Items {
			if cfg.Name == "wsid-route" && cfg.Namespace == "ns" {
				workspaceMainCfg = cfg.DeepCopy()
			}
			if cfg.Name == "wsid-route" && cfg.Namespace == "ws" {
				workspaceCfg = cfg.DeepCopy()
			}
		}

		assert.NotNil(t, workspaceMainCfg)

		traefikMainWorkspaceConfig := workspaceMainCfg.Data["wsid.yml"]
		assert.NotEmpty(t, traefikMainWorkspaceConfig)

		traefikWorkspaceConfig := workspaceCfg.Data["workspace.yml"]
		assert.NotEmpty(t, traefikWorkspaceConfig)

		workspaceConfig := gateway.TraefikConfig{}
		assert.NoError(t, yaml.Unmarshal([]byte(traefikWorkspaceConfig), &workspaceConfig))
		assert.Len(t, workspaceConfig.HTTP.Routers, 2)

		wsid := "wsid-m1-9999"
		assert.Contains(t, workspaceConfig.HTTP.Routers, wsid)
		assert.Len(t, workspaceConfig.HTTP.Routers[wsid].Middlewares, 2)
		assert.Len(t, workspaceConfig.HTTP.Middlewares, 3)

		mwares := []string{wsid + gateway.StripPrefixMiddlewareSuffix}
		for _, mware := range mwares {
			assert.Contains(t, workspaceConfig.HTTP.Middlewares, mware)
			found := false
			for _, r := range workspaceConfig.HTTP.Routers[wsid].Middlewares {
				if r == mware {
					found = true
				}
			}
			assert.True(t, found)
		}

		workspaceMainConfig := gateway.TraefikConfig{}
		assert.NoError(t, yaml.Unmarshal([]byte(traefikMainWorkspaceConfig), &workspaceMainConfig))
		assert.Len(t, workspaceMainConfig.HTTP.Middlewares, 5)

		wsid = "wsid"
		mwares = []string{
			wsid + gateway.AuthMiddlewareSuffix,
			wsid + gateway.StripPrefixMiddlewareSuffix,
			wsid + gateway.HeadersMiddlewareSuffix,
			wsid + gateway.ErrorsMiddlewareSuffix,
			wsid + gateway.RetryMiddlewareSuffix}
		for _, mware := range mwares {
			assert.Contains(t, workspaceMainConfig.HTTP.Middlewares, mware)

			found := false
			for _, r := range workspaceMainConfig.HTTP.Routers[wsid].Middlewares {
				if r == mware {
					found = true
				}
			}
			assert.Truef(t, found, "traefik config route doesn't set middleware '%s'", mware)
		}

		t.Run("testEndpointInMainWorkspaceRoute", func(t *testing.T) {
			assert.Contains(t, workspaceMainConfig.HTTP.Routers, wsid)
			assert.Equal(t, workspaceMainConfig.HTTP.Routers[wsid].Service, wsid)
			assert.Equal(t, workspaceMainConfig.HTTP.Routers[wsid].Rule, fmt.Sprintf("PathPrefix(`/%s`)", wsid))
			assert.Equal(t, workspaceMainConfig.HTTP.Routers[wsid].Priority, 100+len("/"+wsid))
		})

		t.Run("testServerTransportInMainWorkspaceRoute", func(t *testing.T) {
			serverTransportName := wsid

			assert.Len(t, workspaceMainConfig.HTTP.ServersTransports, 1)
			assert.Contains(t, workspaceMainConfig.HTTP.ServersTransports, serverTransportName)

			assert.Len(t, workspaceMainConfig.HTTP.Services, 1)
			assert.Contains(t, workspaceMainConfig.HTTP.Services, wsid)
			assert.Equal(t, workspaceMainConfig.HTTP.Services[wsid].LoadBalancer.ServersTransport, serverTransportName)
		})

		t.Run("testHealthzEndpointInMainWorkspaceRoute", func(t *testing.T) {
			healthzName := "wsid-9999-healthz"
			assert.Contains(t, workspaceMainConfig.HTTP.Routers, healthzName)
			assert.Equal(t, workspaceMainConfig.HTTP.Routers[healthzName].Service, wsid)
			assert.Equal(t, workspaceMainConfig.HTTP.Routers[healthzName].Rule, "Path(`/wsid/m1/9999/healthz`)")
			assert.Equal(t, workspaceMainConfig.HTTP.Routers[healthzName].Priority, 101+len("/"+wsid))
			assert.NotContains(t, workspaceMainConfig.HTTP.Routers[healthzName].Middlewares, "wsid"+gateway.AuthMiddlewareSuffix)
			assert.Contains(t, workspaceMainConfig.HTTP.Routers[healthzName].Middlewares, "wsid"+gateway.StripPrefixMiddlewareSuffix)
			assert.NotContains(t, workspaceMainConfig.HTTP.Routers[healthzName].Middlewares, "wsid"+gateway.HeaderRewriteMiddlewareSuffix)
		})

		t.Run("testHealthzEndpointInWorkspaceRoute", func(t *testing.T) {
			healthzName := "wsid-m1-9999-healthz"
			assert.Contains(t, workspaceConfig.HTTP.Routers, healthzName)
			assert.Equal(t, workspaceConfig.HTTP.Routers[healthzName].Service, healthzName)
			assert.Equal(t, workspaceConfig.HTTP.Routers[healthzName].Rule, "Path(`/m1/9999/healthz`)")
			assert.Equal(t, workspaceConfig.HTTP.Routers[healthzName].Priority, 101+len("/m1/9999"))
			assert.NotContains(t, workspaceConfig.HTTP.Routers[healthzName].Middlewares, healthzName+gateway.AuthMiddlewareSuffix)
			assert.Contains(t, workspaceConfig.HTTP.Routers[healthzName].Middlewares, healthzName+gateway.StripPrefixMiddlewareSuffix)
		})

	})
}

func TestCreateRelocatedObjectsOpenshift(t *testing.T) {
	infrastructure.InitializeForTesting(infrastructure.OpenShiftV4)

	cl, _, objs := getSpecObjects(t, relocatableDevWorkspaceRouting())

	assert.Empty(t, objs.Ingresses)
	assert.Empty(t, objs.Routes)

	t.Run("testPodAdditions", func(t *testing.T) {
		assert.Len(t, objs.PodAdditions.Containers, 1)
		assert.Equal(t, objs.PodAdditions.Containers[0].Name, wsGatewayName)

		assert.Len(t, objs.PodAdditions.Volumes, 1)
		assert.Equal(t, objs.PodAdditions.Volumes[0].Name, wsGatewayName)
	})

	t.Run("traefikConfig", func(t *testing.T) {
		cms := &corev1.ConfigMapList{}
		_ = cl.List(context.TODO(), cms)

		assert.Len(t, cms.Items, 2)

		var workspaceMainCfg *corev1.ConfigMap
		var workspaceCfg *corev1.ConfigMap
		for _, cfg := range cms.Items {
			if cfg.Name == "wsid-route" && cfg.Namespace == "ns" {
				workspaceMainCfg = cfg.DeepCopy()
			}
			if cfg.Name == "wsid-route" && cfg.Namespace == "ws" {
				workspaceCfg = cfg.DeepCopy()
			}
		}

		assert.NotNil(t, workspaceMainCfg, "traefik configuration for the workspace not found")

		traefikMainWorkspaceConfig := workspaceMainCfg.Data["wsid.yml"]
		assert.NotEmpty(t, traefikMainWorkspaceConfig, "No traefik config file found in the main workspace config configmap")

		traefikWorkspaceConfig := workspaceCfg.Data["workspace.yml"]
		assert.NotEmpty(t, traefikWorkspaceConfig, "No traefik config file found in the workspace config configmap")

		workspaceConfig := gateway.TraefikConfig{}
		assert.NoError(t, yaml.Unmarshal([]byte(traefikWorkspaceConfig), &workspaceConfig))

		wsid := "wsid-m1-9999"
		assert.Contains(t, workspaceConfig.HTTP.Routers, wsid)
		assert.Len(t, workspaceConfig.HTTP.Routers[wsid].Middlewares, 2)

		workspaceMainConfig := gateway.TraefikConfig{}
		assert.NoError(t, yaml.Unmarshal([]byte(traefikMainWorkspaceConfig), &workspaceMainConfig))
		assert.Len(t, workspaceMainConfig.HTTP.Middlewares, 6)

		wsid = "wsid"
		mwares := []string{
			wsid + gateway.AuthMiddlewareSuffix,
			wsid + gateway.StripPrefixMiddlewareSuffix,
			wsid + gateway.HeaderRewriteMiddlewareSuffix,
			wsid + gateway.HeadersMiddlewareSuffix,
			wsid + gateway.ErrorsMiddlewareSuffix,
			wsid + gateway.RetryMiddlewareSuffix}
		for _, mware := range mwares {
			assert.Contains(t, workspaceMainConfig.HTTP.Middlewares, mware)

			found := false
			for _, r := range workspaceMainConfig.HTTP.Routers[wsid].Middlewares {
				if r == mware {
					found = true
				}
			}
			assert.Truef(t, found, "traefik config route doesn't set middleware '%s'", mware)
		}

		t.Run("testServerTransportInMainWorkspaceRoute", func(t *testing.T) {
			serverTransportName := wsid

			assert.Len(t, workspaceMainConfig.HTTP.ServersTransports, 1)
			assert.Contains(t, workspaceMainConfig.HTTP.ServersTransports, serverTransportName)

			assert.Len(t, workspaceMainConfig.HTTP.Services, 1)
			assert.Contains(t, workspaceMainConfig.HTTP.Services, wsid)
			assert.Equal(t, workspaceMainConfig.HTTP.Services[wsid].LoadBalancer.ServersTransport, serverTransportName)
		})

		t.Run("testHealthzEndpointInMainWorkspaceRoute", func(t *testing.T) {
			healthzName := "wsid-9999-healthz"
			assert.Contains(t, workspaceMainConfig.HTTP.Routers, healthzName)
			assert.Equal(t, workspaceMainConfig.HTTP.Routers[healthzName].Service, wsid)
			assert.Equal(t, workspaceMainConfig.HTTP.Routers[healthzName].Rule, "Path(`/username/my-workspace/9999/healthz`)")
			assert.NotContains(t, workspaceMainConfig.HTTP.Routers[healthzName].Middlewares, "wsid"+gateway.AuthMiddlewareSuffix)
			assert.Contains(t, workspaceMainConfig.HTTP.Routers[healthzName].Middlewares, "wsid"+gateway.StripPrefixMiddlewareSuffix)
			assert.Contains(t, workspaceMainConfig.HTTP.Routers[healthzName].Middlewares, "wsid"+gateway.HeaderRewriteMiddlewareSuffix)
		})

		t.Run("testHealthzEndpointInWorkspaceRoute", func(t *testing.T) {
			healthzName := "wsid-m1-9999-healthz"
			assert.Contains(t, workspaceConfig.HTTP.Routers, healthzName)
			assert.Equal(t, workspaceConfig.HTTP.Routers[healthzName].Service, healthzName)
			assert.Equal(t, workspaceConfig.HTTP.Routers[healthzName].Rule, "Path(`/9999/healthz`)")
			assert.NotContains(t, workspaceConfig.HTTP.Routers[healthzName].Middlewares, healthzName+gateway.AuthMiddlewareSuffix)
			assert.Contains(t, workspaceConfig.HTTP.Routers[healthzName].Middlewares, healthzName+gateway.StripPrefixMiddlewareSuffix)
		})
	})
}

func TestCreateRelocatedObjectsOpenshiftLegacy(t *testing.T) {
	infrastructure.InitializeForTesting(infrastructure.OpenShiftV4)

	cl, _, objs := getSpecObjectsForManager(t, &chev2.CheCluster{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "che",
			Namespace: "ns",
		},
		Spec: chev2.CheClusterSpec{
			Networking: chev2.CheClusterSpecNetworking{
				Domain:   "down.on.earth",
				Hostname: "over.the.rainbow",
			},
		},
	}, relocatableDevWorkspaceRouting())

	assert.Empty(t, objs.Ingresses)
	assert.Empty(t, objs.Routes)

	t.Run("traefikConfig", func(t *testing.T) {
		cms := &corev1.ConfigMapList{}
		_ = cl.List(context.TODO(), cms)

		assert.Len(t, cms.Items, 2)

		var workspaceMainCfg *corev1.ConfigMap
		var workspaceCfg *corev1.ConfigMap
		for _, cfg := range cms.Items {
			if cfg.Name == "wsid-route" && cfg.Namespace == "ns" {
				workspaceMainCfg = cfg.DeepCopy()
			}
			if cfg.Name == "wsid-route" && cfg.Namespace == "ws" {
				workspaceCfg = cfg.DeepCopy()
			}
		}

		assert.NotNil(t, workspaceMainCfg, "traefik configuration for the workspace not found")

		traefikMainWorkspaceConfig := workspaceMainCfg.Data["wsid.yml"]
		assert.NotEmpty(t, traefikMainWorkspaceConfig, "No traefik config file found in the main workspace config configmap")

		traefikWorkspaceConfig := workspaceCfg.Data["workspace.yml"]
		assert.NotEmpty(t, traefikWorkspaceConfig, "No traefik config file found in the workspace config configmap")

		workspaceConfig := gateway.TraefikConfig{}
		assert.NoError(t, yaml.Unmarshal([]byte(traefikWorkspaceConfig), &workspaceConfig))

		wsid := "wsid-m1-9999"
		assert.Contains(t, workspaceConfig.HTTP.Routers, wsid)
		assert.Len(t, workspaceConfig.HTTP.Routers[wsid].Middlewares, 2)

		workspaceMainConfig := gateway.TraefikConfig{}
		assert.NoError(t, yaml.Unmarshal([]byte(traefikMainWorkspaceConfig), &workspaceMainConfig))
		assert.Len(t, workspaceMainConfig.HTTP.Middlewares, 6)

		wsid = "wsid"
		mwares := []string{
			wsid + gateway.AuthMiddlewareSuffix,
			wsid + gateway.StripPrefixMiddlewareSuffix,
			wsid + gateway.HeaderRewriteMiddlewareSuffix,
			wsid + gateway.HeadersMiddlewareSuffix,
			wsid + gateway.ErrorsMiddlewareSuffix,
			wsid + gateway.RetryMiddlewareSuffix}
		for _, mware := range mwares {
			assert.Contains(t, workspaceMainConfig.HTTP.Middlewares, mware)

			found := false
			for _, r := range workspaceMainConfig.HTTP.Routers[wsid].Middlewares {
				if r == mware {
					found = true
				}
			}
			assert.Truef(t, found, "traefik config route doesn't set middleware '%s'", mware)
		}

		t.Run("testServerTransportInMainWorkspaceRoute", func(t *testing.T) {
			serverTransportName := wsid

			assert.Len(t, workspaceMainConfig.HTTP.ServersTransports, 1)
			assert.Contains(t, workspaceMainConfig.HTTP.ServersTransports, serverTransportName)

			assert.Len(t, workspaceMainConfig.HTTP.Services, 1)
			assert.Contains(t, workspaceMainConfig.HTTP.Services, wsid)
			assert.Equal(t, workspaceMainConfig.HTTP.Services[wsid].LoadBalancer.ServersTransport, serverTransportName)
		})

		t.Run("testHealthzEndpointInMainWorkspaceRoute", func(t *testing.T) {
			healthzName := "wsid-9999-healthz"
			assert.Contains(t, workspaceMainConfig.HTTP.Routers, healthzName)
			assert.Equal(t, workspaceMainConfig.HTTP.Routers[healthzName].Service, wsid)
			assert.Equal(t, workspaceMainConfig.HTTP.Routers[healthzName].Rule, "Path(`/wsid/m1/9999/healthz`)")
			assert.NotContains(t, workspaceMainConfig.HTTP.Routers[healthzName].Middlewares, "wsid"+gateway.AuthMiddlewareSuffix)
			assert.Contains(t, workspaceMainConfig.HTTP.Routers[healthzName].Middlewares, "wsid"+gateway.StripPrefixMiddlewareSuffix)
			assert.Contains(t, workspaceMainConfig.HTTP.Routers[healthzName].Middlewares, "wsid"+gateway.HeaderRewriteMiddlewareSuffix)
		})

		t.Run("testHealthzEndpointInWorkspaceRoute", func(t *testing.T) {
			healthzName := "wsid-m1-9999-healthz"
			assert.Contains(t, workspaceConfig.HTTP.Routers, healthzName)
			assert.Equal(t, workspaceConfig.HTTP.Routers[healthzName].Service, healthzName)
			assert.Equal(t, workspaceConfig.HTTP.Routers[healthzName].Rule, "Path(`/m1/9999/healthz`)")
			assert.NotContains(t, workspaceConfig.HTTP.Routers[healthzName].Middlewares, healthzName+gateway.AuthMiddlewareSuffix)
			assert.Contains(t, workspaceConfig.HTTP.Routers[healthzName].Middlewares, healthzName+gateway.StripPrefixMiddlewareSuffix)
		})
	})
}

func TestUniqueMainEndpoint(t *testing.T) {
	wsid := "wsid123"

	infrastructure.InitializeForTesting(infrastructure.OpenShiftV4)
	cl, _, _ := getSpecObjects(t, &dwo.DevWorkspaceRouting{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "routing",
			Namespace: "ws",
			OwnerReferences: []metav1.OwnerReference{
				{
					APIVersion: "workspace.devfile.io/v1alpha2",
					Kind:       "DevWorkspace",
					Name:       "my-workspace",
					UID:        "uid",
				},
			},
		},
		Spec: dwo.DevWorkspaceRoutingSpec{
			DevWorkspaceId: wsid,
			RoutingClass:   "che",
			Endpoints: map[string]dwo.EndpointList{
				"m1": {
					{
						Name:       "e1",
						TargetPort: 9999,
						Exposure:   dwo.PublicEndpointExposure,
						Protocol:   "https",
						Path:       "/1/",
						Attributes: dwo.Attributes{
							urlRewriteSupportedEndpointAttributeName: apiext.JSON{Raw: []byte("\"true\"")},
							string(dwo.TypeEndpointAttribute):        apiext.JSON{Raw: []byte("\"main\"")},
							uniqueEndpointAttributeName:              apiext.JSON{Raw: []byte("\"true\"")},
						},
					},
				},
			},
		},
	})

	cms := &corev1.ConfigMapList{}
	_ = cl.List(context.TODO(), cms)

	assert.Len(t, cms.Items, 2)

	var workspaceMainCfg *corev1.ConfigMap
	var workspaceCfg *corev1.ConfigMap
	for _, cfg := range cms.Items {
		if cfg.Name == wsid+"-route" && cfg.Namespace == "ns" {
			workspaceMainCfg = cfg.DeepCopy()
		}
		if cfg.Name == wsid+"-route" && cfg.Namespace == "ws" {
			workspaceCfg = cfg.DeepCopy()
		}
	}

	traefikWorkspaceConfig := workspaceCfg.Data["workspace.yml"]
	workspaceConfig := gateway.TraefikConfig{}
	assert.NoError(t, yaml.Unmarshal([]byte(traefikWorkspaceConfig), &workspaceConfig))

	traefikMainWorkspaceConfig := workspaceMainCfg.Data[wsid+".yml"]
	workspaceMainConfig := gateway.TraefikConfig{}
	assert.NoError(t, yaml.Unmarshal([]byte(traefikMainWorkspaceConfig), &workspaceMainConfig))

	t.Run("testHealthzEndpointInMainWorkspaceRoute", func(t *testing.T) {
		healthzName := wsid + "-e1-healthz"
		assert.Contains(t, workspaceMainConfig.HTTP.Routers, healthzName)
		assert.Equal(t, workspaceMainConfig.HTTP.Routers[healthzName].Service, wsid)
		assert.Equal(t, workspaceMainConfig.HTTP.Routers[healthzName].Rule, "Path(`/username/my-workspace/e1/healthz`)")
		assert.NotContains(t, workspaceMainConfig.HTTP.Routers[healthzName].Middlewares, wsid+gateway.AuthMiddlewareSuffix)
		assert.Contains(t, workspaceMainConfig.HTTP.Routers[healthzName].Middlewares, wsid+gateway.StripPrefixMiddlewareSuffix)
		assert.Contains(t, workspaceMainConfig.HTTP.Routers[healthzName].Middlewares, wsid+gateway.HeaderRewriteMiddlewareSuffix)
	})

	t.Run("testHealthzEndpointInWorkspaceRoute", func(t *testing.T) {
		healthzName := wsid + "-m1-e1-healthz"
		assert.Contains(t, workspaceConfig.HTTP.Routers, healthzName)
		assert.Equal(t, workspaceConfig.HTTP.Routers[healthzName].Service, healthzName)
		assert.Equal(t, workspaceConfig.HTTP.Routers[healthzName].Rule, "Path(`/e1/healthz`)")
		assert.NotContains(t, workspaceConfig.HTTP.Routers[healthzName].Middlewares, healthzName+gateway.AuthMiddlewareSuffix)
		assert.Contains(t, workspaceConfig.HTTP.Routers[healthzName].Middlewares, healthzName+gateway.StripPrefixMiddlewareSuffix)
	})
}

func TestUniqueMainEndpointLegacy(t *testing.T) {
	wsid := "wsid123"

	infrastructure.InitializeForTesting(infrastructure.OpenShiftV4)

	routing := &dwo.DevWorkspaceRouting{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "routing",
			Namespace: "ws",
			OwnerReferences: []metav1.OwnerReference{
				{
					APIVersion: "workspace.devfile.io/v1alpha2",
					Kind:       "DevWorkspace",
					Name:       "my-workspace",
					UID:        "uid",
				},
			},
		},
		Spec: dwo.DevWorkspaceRoutingSpec{
			DevWorkspaceId: wsid,
			RoutingClass:   "che",
			Endpoints: map[string]dwo.EndpointList{
				"m1": {
					{
						Name:       "e1",
						TargetPort: 9999,
						Exposure:   dwo.PublicEndpointExposure,
						Protocol:   "https",
						Path:       "/1/",
						Attributes: dwo.Attributes{
							urlRewriteSupportedEndpointAttributeName: apiext.JSON{Raw: []byte("\"true\"")},
							string(dwo.TypeEndpointAttribute):        apiext.JSON{Raw: []byte("\"main\"")},
							uniqueEndpointAttributeName:              apiext.JSON{Raw: []byte("\"true\"")},
						},
					},
				},
			},
		},
	}

	cl, _, _ := getSpecObjectsForManager(t, &chev2.CheCluster{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "che",
			Namespace: "ns",
		},
		Spec: chev2.CheClusterSpec{
			Networking: chev2.CheClusterSpecNetworking{
				Domain:   "down.on.earth",
				Hostname: "over.the.rainbow",
			},
		},
	}, routing)

	cms := &corev1.ConfigMapList{}
	_ = cl.List(context.TODO(), cms)

	assert.Len(t, cms.Items, 2)

	var workspaceMainCfg *corev1.ConfigMap
	var workspaceCfg *corev1.ConfigMap
	for _, cfg := range cms.Items {
		if cfg.Name == wsid+"-route" && cfg.Namespace == "ns" {
			workspaceMainCfg = cfg.DeepCopy()
		}
		if cfg.Name == wsid+"-route" && cfg.Namespace == "ws" {
			workspaceCfg = cfg.DeepCopy()
		}
	}

	traefikWorkspaceConfig := workspaceCfg.Data["workspace.yml"]
	workspaceConfig := gateway.TraefikConfig{}
	assert.NoError(t, yaml.Unmarshal([]byte(traefikWorkspaceConfig), &workspaceConfig))

	traefikMainWorkspaceConfig := workspaceMainCfg.Data[wsid+".yml"]
	workspaceMainConfig := gateway.TraefikConfig{}
	assert.NoError(t, yaml.Unmarshal([]byte(traefikMainWorkspaceConfig), &workspaceMainConfig))

	t.Run("testHealthzEndpointInMainWorkspaceRoute", func(t *testing.T) {
		healthzName := wsid + "-e1-healthz"
		assert.Contains(t, workspaceMainConfig.HTTP.Routers, healthzName)
		assert.Equal(t, workspaceMainConfig.HTTP.Routers[healthzName].Service, wsid)
		assert.Equal(t, workspaceMainConfig.HTTP.Routers[healthzName].Rule, "Path(`/"+wsid+"/m1/e1/healthz`)")
		assert.NotContains(t, workspaceMainConfig.HTTP.Routers[healthzName].Middlewares, wsid+gateway.AuthMiddlewareSuffix)
		assert.Contains(t, workspaceMainConfig.HTTP.Routers[healthzName].Middlewares, wsid+gateway.StripPrefixMiddlewareSuffix)
		assert.Contains(t, workspaceMainConfig.HTTP.Routers[healthzName].Middlewares, wsid+gateway.HeaderRewriteMiddlewareSuffix)
	})

	t.Run("testHealthzEndpointInWorkspaceRoute", func(t *testing.T) {
		healthzName := wsid + "-m1-e1-healthz"
		assert.Contains(t, workspaceConfig.HTTP.Routers, healthzName)
		assert.Equal(t, workspaceConfig.HTTP.Routers[healthzName].Service, healthzName)
		assert.Equal(t, workspaceConfig.HTTP.Routers[healthzName].Rule, "Path(`/m1/e1/healthz`)")
		assert.NotContains(t, workspaceConfig.HTTP.Routers[healthzName].Middlewares, healthzName+gateway.AuthMiddlewareSuffix)
		assert.Contains(t, workspaceConfig.HTTP.Routers[healthzName].Middlewares, healthzName+gateway.StripPrefixMiddlewareSuffix)
	})
}

func TestCreateSubDomainObjects(t *testing.T) {
	testCommon := func(infra infrastructure.Type) solvers.RoutingObjects {
		infrastructure.InitializeForTesting(infra)

		cl, _, objs := getSpecObjects(t, subdomainDevWorkspaceRouting())

		t.Run("testPodAdditions", func(t *testing.T) {
			if len(objs.PodAdditions.Containers) != 1 || objs.PodAdditions.Containers[0].Name != wsGatewayName {
				t.Error("expected Container pod addition with Workspace Gateway. Got ", objs.PodAdditions)
			}
			if len(objs.PodAdditions.Volumes) != 1 || objs.PodAdditions.Volumes[0].Name != wsGatewayName {
				t.Error("expected Volume pod addition for workspace gateway. Got ", objs.PodAdditions)
			}
		})

		for i := range objs.Services {
			t.Run(fmt.Sprintf("service-%d", i), func(t *testing.T) {
				svc := &objs.Services[i]
				if svc.Labels[dwConstants.DevWorkspaceIDLabel] != "wsid" {
					t.Errorf("The workspace ID should be recorded in the service labels")
				}
			})
		}

		t.Run("noWorkspaceTraefikConfig", func(t *testing.T) {
			cms := &corev1.ConfigMapList{}
			_ = cl.List(context.TODO(), cms)

			if len(cms.Items) != 2 {
				t.Errorf("there should be 2 configmaps create but found: %d", len(cms.Items))
			}
		})

		return objs
	}

	t.Run("expectedIngresses", func(t *testing.T) {
		objs := testCommon(infrastructure.Kubernetes)
		if len(objs.Ingresses) != 3 {
			t.Error("Expected 3 ingress, found ", len(objs.Ingresses))
		}
		if objs.Ingresses[0].Spec.Rules[0].Host != "username-my-workspace-e1.down.on.earth" {
			t.Error("Expected Ingress host 'username-my-workspace-e1.down.on.earth', but got ", objs.Ingresses[0].Spec.Rules[0].Host)
		}
		if objs.Ingresses[1].Spec.Rules[0].Host != "username-my-workspace-e2.down.on.earth" {
			t.Error("Expected Ingress host 'username-my-workspace-e2.down.on.earth', but got ", objs.Ingresses[1].Spec.Rules[0].Host)
		}
		if objs.Ingresses[2].Spec.Rules[0].Host != "username-my-workspace-e3.down.on.earth" {
			t.Error("Expected Ingress host 'username-my-workspace-e3.down.on.earth', but got ", objs.Ingresses[2].Spec.Rules[0].Host)
		}
	})

	t.Run("expectedRoutes", func(t *testing.T) {
		objs := testCommon(infrastructure.OpenShiftV4)
		if len(objs.Routes) != 3 {
			t.Error("Expected 3 Routes, found ", len(objs.Routes))
		}
		if objs.Routes[0].Spec.Host != "username-my-workspace-e1.down.on.earth" {
			t.Error("Expected Route host 'username-my-workspace-e1.down.on.earth', but got ", objs.Routes[0].Spec.Host)
		}
	})
}

func TestCreateSubDomainObjectsLegacy(t *testing.T) {
	testCommon := func(infra infrastructure.Type) solvers.RoutingObjects {
		infrastructure.InitializeForTesting(infra)

		cl, _, objs := getSpecObjectsForManager(t, &chev2.CheCluster{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "che",
				Namespace: "ns",
			},
			Spec: chev2.CheClusterSpec{
				Networking: chev2.CheClusterSpecNetworking{
					Domain:   "down.on.earth",
					Hostname: "over.the.rainbow",
				},
			},
		}, subdomainDevWorkspaceRouting())

		t.Run("testPodAdditions", func(t *testing.T) {
			if len(objs.PodAdditions.Containers) != 1 || objs.PodAdditions.Containers[0].Name != wsGatewayName {
				t.Error("expected Container pod addition with Workspace Gateway. Got ", objs.PodAdditions)
			}
			if len(objs.PodAdditions.Volumes) != 1 || objs.PodAdditions.Volumes[0].Name != wsGatewayName {
				t.Error("expected Volume pod addition for workspace gateway. Got ", objs.PodAdditions)
			}
		})

		for i := range objs.Services {
			t.Run(fmt.Sprintf("service-%d", i), func(t *testing.T) {
				svc := &objs.Services[i]
				if svc.Labels[dwConstants.DevWorkspaceIDLabel] != "wsid" {
					t.Errorf("The workspace ID should be recorded in the service labels")
				}
			})
		}

		t.Run("noWorkspaceTraefikConfig", func(t *testing.T) {
			cms := &corev1.ConfigMapList{}
			_ = cl.List(context.TODO(), cms)

			if len(cms.Items) != 2 {
				t.Errorf("there should be 2 configmaps create but found: %d", len(cms.Items))
			}
		})

		return objs
	}

	t.Run("expectedIngresses", func(t *testing.T) {
		objs := testCommon(infrastructure.Kubernetes)
		if len(objs.Ingresses) != 3 {
			t.Error("Expected 3 ingress, found ", len(objs.Ingresses))
		}
		if objs.Ingresses[0].Spec.Rules[0].Host != "wsid-1.down.on.earth" {
			t.Error("Expected Ingress host 'wsid-1.down.on.earth', but got ", objs.Ingresses[0].Spec.Rules[0].Host)
		}
		if objs.Ingresses[1].Spec.Rules[0].Host != "wsid-2.down.on.earth" {
			t.Error("Expected Ingress host 'wsid-2.down.on.earth', but got ", objs.Ingresses[1].Spec.Rules[0].Host)
		}
		if objs.Ingresses[2].Spec.Rules[0].Host != "wsid-3.down.on.earth" {
			t.Error("Expected Ingress host 'wsid-3.down.on.earth', but got ", objs.Ingresses[2].Spec.Rules[0].Host)
		}
	})

	t.Run("expectedRoutes", func(t *testing.T) {
		objs := testCommon(infrastructure.OpenShiftV4)
		if len(objs.Routes) != 3 {
			t.Error("Expected 3 Routes, found ", len(objs.Routes))
		}
		if objs.Routes[0].Spec.Host != "wsid-1.down.on.earth" {
			t.Error("Expected Route host 'wsid-1.down.on.earth', but got ", objs.Routes[0].Spec.Host)
		}
	})
}

func TestReportRelocatableExposedEndpoints(t *testing.T) {
	// kubernetes
	infrastructure.InitializeForTesting(infrastructure.Kubernetes)

	routing := relocatableDevWorkspaceRouting()
	_, solver, objs := getSpecObjects(t, routing)

	exposed, ready, err := solver.GetExposedEndpoints(routing.Spec.Endpoints, objs)
	if err != nil {
		t.Fatal(err)
	}

	if !ready {
		t.Errorf("The exposed endpoints should have been ready.")
	}

	if len(exposed) != 1 {
		t.Errorf("There should have been 1 exposed endpoins but found %d", len(exposed))
	}

	m1, ok := exposed["m1"]
	if !ok {
		t.Errorf("The exposed endpoints should have been defined on the m1 component.")
	}

	if len(m1) != 3 {
		t.Fatalf("There should have been 3 endpoints for m1.")
	}

	e1 := m1[0]
	if e1.Name != "e1" {
		t.Errorf("The first endpoint should have been e1 but is %s", e1.Name)
	}
	if e1.Url != "https://over.the.rainbow/username/my-workspace/9999/1/" {
		t.Errorf("The e1 endpoint should have the following URL: '%s' but has '%s'.", "https://over.the.rainbow/username/my-workspace/9999/1/", e1.Url)
	}

	e2 := m1[1]
	if e2.Name != "e2" {
		t.Errorf("The second endpoint should have been e2 but is %s", e1.Name)
	}
	if e2.Url != "https://over.the.rainbow/username/my-workspace/9999/2.js" {
		t.Errorf("The e2 endpoint should have the following URL: '%s' but has '%s'.", "https://over.the.rainbow/username/my-workspace/9999/2.js", e2.Url)
	}

	e3 := m1[2]
	if e3.Name != "e3" {
		t.Errorf("The third endpoint should have been e3 but is %s", e1.Name)
	}
	if e3.Url != "https://over.the.rainbow/username/my-workspace/9999/" {
		t.Errorf("The e3 endpoint should have the following URL: '%s' but has '%s'.", "https://over.the.rainbow/username/my-workspace/9999/", e3.Url)
	}
}

func TestReportRelocatableExposedEndpointsLegacy(t *testing.T) {
	// kubernetes
	infrastructure.InitializeForTesting(infrastructure.Kubernetes)

	routing := relocatableDevWorkspaceRouting()
	_, solver, objs := getSpecObjectsForManager(t, &chev2.CheCluster{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "che",
			Namespace: "ns",
		},
		Spec: chev2.CheClusterSpec{
			Networking: chev2.CheClusterSpecNetworking{
				Domain:   "down.on.earth",
				Hostname: "over.the.rainbow",
			},
		},
	}, routing)

	exposed, ready, err := solver.GetExposedEndpoints(routing.Spec.Endpoints, objs)
	if err != nil {
		t.Fatal(err)
	}

	if !ready {
		t.Errorf("The exposed endpoints should have been ready.")
	}

	if len(exposed) != 1 {
		t.Errorf("There should have been 1 exposed endpoins but found %d", len(exposed))
	}

	m1, ok := exposed["m1"]
	if !ok {
		t.Errorf("The exposed endpoints should have been defined on the m1 component.")
	}

	if len(m1) != 3 {
		t.Fatalf("There should have been 3 endpoints for m1.")
	}

	e1 := m1[0]
	if e1.Name != "e1" {
		t.Errorf("The first endpoint should have been e1 but is %s", e1.Name)
	}
	if e1.Url != "https://over.the.rainbow/wsid/m1/9999/1/" {
		t.Errorf("The e1 endpoint should have the following URL: '%s' but has '%s'.", "https://over.the.rainbow/wsid/m1/9999/1/", e1.Url)
	}

	e2 := m1[1]
	if e2.Name != "e2" {
		t.Errorf("The second endpoint should have been e2 but is %s", e1.Name)
	}
	if e2.Url != "https://over.the.rainbow/wsid/m1/9999/2.js" {
		t.Errorf("The e2 endpoint should have the following URL: '%s' but has '%s'.", "https://over.the.rainbow/wsid/m1/9999/2.js", e2.Url)
	}

	e3 := m1[2]
	if e3.Name != "e3" {
		t.Errorf("The third endpoint should have been e3 but is %s", e1.Name)
	}
	if e3.Url != "https://over.the.rainbow/wsid/m1/9999/" {
		t.Errorf("The e3 endpoint should have the following URL: '%s' but has '%s'.", "https://over.the.rainbow/wsid/m1/9999/", e3.Url)
	}
}

func TestExposeEndpoints(t *testing.T) {
	infrastructure.InitializeForTesting(infrastructure.Kubernetes)

	routing := &dwo.DevWorkspaceRouting{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "routing",
			Namespace: "ws",
			OwnerReferences: []metav1.OwnerReference{
				{
					APIVersion: "workspace.devfile.io/v1alpha2",
					Kind:       "DevWorkspace",
					Name:       "my-workspace",
					UID:        "uid",
				},
			},
		},
		Spec: dwo.DevWorkspaceRoutingSpec{
			DevWorkspaceId: "wsid",
			RoutingClass:   "che",
			Endpoints: map[string]dwo.EndpointList{
				"server-internal": {
					{
						Name:       "server-int",
						TargetPort: 8081,
						Exposure:   dwo.InternalEndpointExposure,
						Protocol:   "http",
						Attributes: map[string]apiext.JSON{
							"urlRewriteSupported": {Raw: []byte("\"true\"")},
							"cookiesAuthEnabled":  {Raw: []byte("\"true\"")},
						},
					},
				},
				"server-internal-no-rewrite": {
					{
						Name:       "server-int-nr",
						TargetPort: 8084,
						Exposure:   dwo.InternalEndpointExposure,
						Protocol:   "http",
					},
				},
				"server-none": {
					{
						Name:       "server-int",
						TargetPort: 8080,
						Exposure:   dwo.NoneEndpointExposure,
						Protocol:   "http",
						Attributes: map[string]apiext.JSON{
							"urlRewriteSupported": {Raw: []byte("\"true\"")},
							"cookiesAuthEnabled":  {Raw: []byte("\"true\"")},
						},
					},
				},
				"server-none-no-rewrite": {
					{
						Name:       "server-none-nr",
						TargetPort: 8083,
						Exposure:   dwo.NoneEndpointExposure,
						Protocol:   "http",
					},
				},
				"server-public": {
					{
						Name:       "server-pub",
						TargetPort: 8082,
						Exposure:   dwo.PublicEndpointExposure,
						Protocol:   "http",
						Attributes: map[string]apiext.JSON{
							"urlRewriteSupported": {Raw: []byte("\"true\"")},
							"cookiesAuthEnabled":  {Raw: []byte("\"true\"")},
						},
					},
				},
				"server-public-no-rewrite": {
					{
						Name:       "server-pub-nr",
						TargetPort: 8085,
						Exposure:   dwo.PublicEndpointExposure,
						Protocol:   "http",
					},
				},
			},
		},
	}

	_, solver, objs := getSpecObjects(t, routing)

	assert.Equal(t, 1, len(objs.Ingresses))

	exposed, ready, err := solver.GetExposedEndpoints(routing.Spec.Endpoints, objs)
	assert.Nil(t, err)
	assert.True(t, ready)
	assert.Equal(t, 4, len(exposed))

	si, ok := exposed["server-internal"]
	assert.True(t, ok)
	assert.Equal(t, 1, len(si))
	assert.Equal(t, "server-int", si[0].Name)
	assert.Equal(t, "http://wsid-service.ws.svc:8081", si[0].Url)

	sinr, ok := exposed["server-internal-no-rewrite"]
	assert.True(t, ok)
	assert.Equal(t, 1, len(sinr))
	assert.Equal(t, "server-int-nr", sinr[0].Name)
	assert.Equal(t, "http://wsid-service.ws.svc:8084", sinr[0].Url)

	sp, ok := exposed["server-public"]
	assert.True(t, ok)
	assert.Equal(t, 1, len(sp))
	assert.Equal(t, "server-pub", sp[0].Name)
	assert.Equal(t, "https://over.the.rainbow/username/my-workspace/8082/", sp[0].Url)

	spnr, ok := exposed["server-public-no-rewrite"]
	assert.True(t, ok)
	assert.Equal(t, 1, len(spnr))
	assert.Equal(t, "server-pub-nr", spnr[0].Name)
	assert.Equal(t, "http://username-my-workspace-server-pub-nr.down.on.earth/", spnr[0].Url)
}

func TestExposeEndpointsLegacy(t *testing.T) {
	infrastructure.InitializeForTesting(infrastructure.Kubernetes)

	routing := &dwo.DevWorkspaceRouting{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "routing",
			Namespace: "ws",
			OwnerReferences: []metav1.OwnerReference{
				{
					APIVersion: "workspace.devfile.io/v1alpha2",
					Kind:       "DevWorkspace",
					Name:       "my-workspace",
					UID:        "uid",
				},
			},
		},
		Spec: dwo.DevWorkspaceRoutingSpec{
			DevWorkspaceId: "wsid",
			RoutingClass:   "che",
			Endpoints: map[string]dwo.EndpointList{
				"server-internal": {
					{
						Name:       "server-int",
						TargetPort: 8081,
						Exposure:   dwo.InternalEndpointExposure,
						Protocol:   "http",
						Attributes: map[string]apiext.JSON{
							"urlRewriteSupported": {Raw: []byte("\"true\"")},
							"cookiesAuthEnabled":  {Raw: []byte("\"true\"")},
						},
					},
				},
				"server-internal-no-rewrite": {
					{
						Name:       "server-int-nr",
						TargetPort: 8084,
						Exposure:   dwo.InternalEndpointExposure,
						Protocol:   "http",
					},
				},
				"server-none": {
					{
						Name:       "server-int",
						TargetPort: 8080,
						Exposure:   dwo.NoneEndpointExposure,
						Protocol:   "http",
						Attributes: map[string]apiext.JSON{
							"urlRewriteSupported": {Raw: []byte("\"true\"")},
							"cookiesAuthEnabled":  {Raw: []byte("\"true\"")},
						},
					},
				},
				"server-none-no-rewrite": {
					{
						Name:       "server-none-nr",
						TargetPort: 8083,
						Exposure:   dwo.NoneEndpointExposure,
						Protocol:   "http",
					},
				},
				"server-public": {
					{
						Name:       "server-pub",
						TargetPort: 8082,
						Exposure:   dwo.PublicEndpointExposure,
						Protocol:   "http",
						Attributes: map[string]apiext.JSON{
							"urlRewriteSupported": {Raw: []byte("\"true\"")},
							"cookiesAuthEnabled":  {Raw: []byte("\"true\"")},
						},
					},
				},
				"server-public-no-rewrite": {
					{
						Name:       "server-pub-nr",
						TargetPort: 8085,
						Exposure:   dwo.PublicEndpointExposure,
						Protocol:   "http",
					},
				},
			},
		},
	}

	_, solver, objs := getSpecObjectsForManager(t, &chev2.CheCluster{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "che",
			Namespace: "ns",
		},
		Spec: chev2.CheClusterSpec{
			Networking: chev2.CheClusterSpecNetworking{
				Domain:   "down.on.earth",
				Hostname: "over.the.rainbow",
			},
		},
	}, routing)

	assert.Equal(t, 1, len(objs.Ingresses))

	exposed, ready, err := solver.GetExposedEndpoints(routing.Spec.Endpoints, objs)
	assert.Nil(t, err)
	assert.True(t, ready)
	assert.Equal(t, 4, len(exposed))

	si, ok := exposed["server-internal"]
	assert.True(t, ok)
	assert.Equal(t, 1, len(si))
	assert.Equal(t, "server-int", si[0].Name)
	assert.Equal(t, "http://wsid-service.ws.svc:8081", si[0].Url)

	sinr, ok := exposed["server-internal-no-rewrite"]
	assert.True(t, ok)
	assert.Equal(t, 1, len(sinr))
	assert.Equal(t, "server-int-nr", sinr[0].Name)
	assert.Equal(t, "http://wsid-service.ws.svc:8084", sinr[0].Url)

	sp, ok := exposed["server-public"]
	assert.True(t, ok)
	assert.Equal(t, 1, len(sp))
	assert.Equal(t, "server-pub", sp[0].Name)
	assert.Equal(t, "https://over.the.rainbow/wsid/server-public/8082/", sp[0].Url)

	spnr, ok := exposed["server-public-no-rewrite"]
	assert.True(t, ok)
	assert.Equal(t, 1, len(spnr))
	assert.Equal(t, "server-pub-nr", spnr[0].Name)
	assert.Equal(t, "http://wsid-1.down.on.earth/", spnr[0].Url)
}

func TestReportSubdomainExposedEndpoints(t *testing.T) {
	infrastructure.InitializeForTesting(infrastructure.Kubernetes)
	routing := subdomainDevWorkspaceRouting()
	_, solver, objs := getSpecObjects(t, routing)

	exposed, ready, err := solver.GetExposedEndpoints(routing.Spec.Endpoints, objs)
	if err != nil {
		t.Fatal(err)
	}

	if !ready {
		t.Errorf("The exposed endpoints should have been ready.")
	}

	if len(exposed) != 1 {
		t.Errorf("There should have been 1 exposed endpoins but found %d", len(exposed))
	}

	m1, ok := exposed["m1"]
	if !ok {
		t.Errorf("The exposed endpoints should have been defined on the m1 component.")
	}

	if len(m1) != 3 {
		t.Fatalf("There should have been 3 endpoints for m1.")
	}

	e1 := m1[0]
	if e1.Name != "e1" {
		t.Errorf("The first endpoint should have been e1 but is %s", e1.Name)
	}
	if e1.Url != "https://username-my-workspace-e1.down.on.earth/1/" {
		t.Errorf("The e1 endpoint should have the following URL: '%s' but has '%s'.", "https://username-my-workspace-e1.down.on.earth/1/", e1.Url)
	}

	e2 := m1[1]
	if e2.Name != "e2" {
		t.Errorf("The second endpoint should have been e2 but is %s", e1.Name)
	}
	if e2.Url != "https://username-my-workspace-e2.down.on.earth/2.js" {
		t.Errorf("The e2 endpoint should have the following URL: '%s' but has '%s'.", "https://username-my-workspace-e2.down.on.earth/2.js", e2.Url)
	}

	e3 := m1[2]
	if e3.Name != "e3" {
		t.Errorf("The third endpoint should have been e3 but is %s", e1.Name)
	}
	if e3.Url != "http://username-my-workspace-e3.down.on.earth/" {
		t.Errorf("The e3 endpoint should have the following URL: '%s' but has '%s'.", "http://username-my-workspace-e3.down.on.earth/", e3.Url)
	}
}

func TestReportSubdomainExposedEndpointsLongUsername(t *testing.T) {
	infrastructure.InitializeForTesting(infrastructure.Kubernetes)
	routing := subdomainDevWorkspaceRouting()
	_, solver, objs := getSpecObjectsForManager(t, &chev2.CheCluster{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "che",
			Namespace: "ns",
		},
		Spec: chev2.CheClusterSpec{
			Networking: chev2.CheClusterSpecNetworking{
				Domain:   "down.on.earth",
				Hostname: "over.the.rainbow",
			},
		},
	},
		routing,
		// use legacy routing
		userProfileSecret("a-very-very-very-very-very-very-very-very-very-very-long-username"))

	exposed, ready, err := solver.GetExposedEndpoints(routing.Spec.Endpoints, objs)
	if err != nil {
		t.Fatal(err)
	}

	if !ready {
		t.Errorf("The exposed endpoints should have been ready.")
	}

	if len(exposed) != 1 {
		t.Errorf("There should have been 1 exposed endpoins but found %d", len(exposed))
	}

	m1, ok := exposed["m1"]
	if !ok {
		t.Errorf("The exposed endpoints should have been defined on the m1 component.")
	}

	if len(m1) != 3 {
		t.Fatalf("There should have been 3 endpoints for m1.")
	}

	e1 := m1[0]
	if e1.Name != "e1" {
		t.Errorf("The first endpoint should have been e1 but is %s", e1.Name)
	}
	if e1.Url != "https://wsid-e1.down.on.earth/1/" {
		t.Errorf("The e1 endpoint should have the following URL: '%s' but has '%s'.", "https://wsid-e1.down.on.earth/1/", e1.Url)
	}

	e2 := m1[1]
	if e2.Name != "e2" {
		t.Errorf("The second endpoint should have been e2 but is %s", e1.Name)
	}
	if e2.Url != "https://wsid-e2.down.on.earth/2.js" {
		t.Errorf("The e2 endpoint should have the following URL: '%s' but has '%s'.", "https://wsid-e2.down.on.earth/2.js", e2.Url)
	}

	e3 := m1[2]
	if e3.Name != "e3" {
		t.Errorf("The third endpoint should have been e3 but is %s", e1.Name)
	}
	if e3.Url != "http://wsid-e3.down.on.earth/" {
		t.Errorf("The e3 endpoint should have the following URL: '%s' but has '%s'.", "https://wsid-e3.down.on.earth/", e3.Url)
	}
}

func TestReportSubdomainExposedEndpointsLegacy(t *testing.T) {
	infrastructure.InitializeForTesting(infrastructure.Kubernetes)
	routing := subdomainDevWorkspaceRouting()
	_, solver, objs := getSpecObjectsForManager(t, &chev2.CheCluster{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "che",
			Namespace: "ns",
		},
		Spec: chev2.CheClusterSpec{
			Networking: chev2.CheClusterSpecNetworking{
				Domain:   "down.on.earth",
				Hostname: "over.the.rainbow",
			},
		},
	}, routing)

	exposed, ready, err := solver.GetExposedEndpoints(routing.Spec.Endpoints, objs)
	if err != nil {
		t.Fatal(err)
	}

	if !ready {
		t.Errorf("The exposed endpoints should have been ready.")
	}

	if len(exposed) != 1 {
		t.Errorf("There should have been 1 exposed endpoins but found %d", len(exposed))
	}

	m1, ok := exposed["m1"]
	if !ok {
		t.Errorf("The exposed endpoints should have been defined on the m1 component.")
	}

	if len(m1) != 3 {
		t.Fatalf("There should have been 3 endpoints for m1.")
	}

	e1 := m1[0]
	if e1.Name != "e1" {
		t.Errorf("The first endpoint should have been e1 but is %s", e1.Name)
	}
	if e1.Url != "https://wsid-1.down.on.earth/1/" {
		t.Errorf("The e1 endpoint should have the following URL: '%s' but has '%s'.", "https://wsid-1.down.on.earth/1/", e1.Url)
	}

	e2 := m1[1]
	if e2.Name != "e2" {
		t.Errorf("The second endpoint should have been e2 but is %s", e1.Name)
	}
	if e2.Url != "https://wsid-2.down.on.earth/2.js" {
		t.Errorf("The e2 endpoint should have the following URL: '%s' but has '%s'.", "https://wsid-2.down.on.earth/2.js", e2.Url)
	}

	e3 := m1[2]
	if e3.Name != "e3" {
		t.Errorf("The third endpoint should have been e3 but is %s", e1.Name)
	}
	if e3.Url != "http://wsid-3.down.on.earth/" {
		t.Errorf("The e3 endpoint should have the following URL: '%s' but has '%s'.", "https://wsid-3.down.on.earth/", e3.Url)
	}
}

func TestFinalize(t *testing.T) {
	infrastructure.InitializeForTesting(infrastructure.Kubernetes)
	routing := relocatableDevWorkspaceRouting()
	cl, slv, _ := getSpecObjects(t, routing)

	// the create test checks that during the above call, the solver created the 2 traefik configmaps
	// (1 for the main config and the second for the devworkspace)

	// now, let the solver finalize the routing
	if err := slv.Finalize(routing); err != nil {
		t.Fatal(err)
	}

	cms := &corev1.ConfigMapList{}
	_ = cl.List(context.TODO(), cms)

	if len(cms.Items) != 0 {
		t.Fatalf("There should be just 0 configmaps after routing finalization, but there were %d found", len(cms.Items))
	}
}

func TestEndpointsAlwaysOnSecureProtocolsWhenExposedThroughGateway(t *testing.T) {
	infrastructure.InitializeForTesting(infrastructure.Kubernetes)
	routing := relocatableDevWorkspaceRouting()
	_, slv, objs := getSpecObjects(t, routing)

	exposed, ready, err := slv.GetExposedEndpoints(routing.Spec.Endpoints, objs)
	if err != nil {
		t.Fatal(err)
	}

	if !ready {
		t.Errorf("The exposed endpoints should be considered ready.")
	}

	for _, endpoints := range exposed {
		for _, endpoint := range endpoints {
			if !strings.HasPrefix(endpoint.Url, "https://") {
				t.Errorf("The endpoint %s should be exposed on https.", endpoint.Url)
			}
		}
	}
}

func TestUsesIngressAnnotationsForWorkspaceEndpointIngresses(t *testing.T) {
	infrastructure.InitializeForTesting(infrastructure.Kubernetes)

	mgr := &chev2.CheCluster{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "che",
			Namespace: "ns",
		},
		Spec: chev2.CheClusterSpec{
			Networking: chev2.CheClusterSpecNetworking{
				Hostname: "over.the.rainbow",
				Domain:   "down.on.earth",
				Annotations: map[string]string{
					"a": "b",
				},
			},
		},
	}

	_, _, objs := getSpecObjectsForManager(t, mgr, subdomainDevWorkspaceRouting(), userProfileSecret("username"))

	if len(objs.Ingresses) != 3 {
		t.Fatalf("Unexpected number of generated ingresses: %d", len(objs.Ingresses))
	}

	ingress := objs.Ingresses[0]
	if len(ingress.Annotations) != 3 {
		// 3 annotations - a => b, endpoint-name and component-name
		t.Fatalf("Unexpected number of annotations on the generated ingress: %d", len(ingress.Annotations))
	}

	if ingress.Annotations["a"] != "b" {
		t.Errorf("Unexpected value of the custom Che Cluster endpoint ingress annotation")
	}
}

func TestUsesEndpointAnnotationsForWorkspaceEndpointIngresses(t *testing.T) {
	infrastructure.InitializeForTesting(infrastructure.Kubernetes)

	mgr := &chev2.CheCluster{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "che",
			Namespace: "ns",
		},
		Spec: chev2.CheClusterSpec{
			Networking: chev2.CheClusterSpecNetworking{
				Hostname: "over.the.rainbow",
				Domain:   "down.on.earth",
				Annotations: map[string]string{
					"a": "b",
				},
			},
		},
	}

	_, _, objs := getSpecObjectsForManager(t, mgr, endpointAnnotationDevWorkspaceRouting(), userProfileSecret("username"))

	if len(objs.Ingresses) != 3 {
		t.Fatalf("Unexpected number of generated ingresses: %d", len(objs.Ingresses))
	}

	for _, ingress := range objs.Ingresses {
		if len(ingress.Annotations) != 5 {
			// 5 annotations - a => b, endpoint-name, component-name and 2 devfile endpoint annotations
			t.Fatalf("Unexpected number of annotations on the generated ingress: %d", len(ingress.Annotations))
		}

		if ingress.Annotations["a"] != "b" {
			t.Errorf("Unexpected value of the Che Cluster custom endpoint ingress annotation")
		}

		for key, expectedValue := range devfileEndpointAnnotations {
			if actualValue, ok := ingress.Annotations[key]; !ok {
				t.Fatalf("Missing devfile endpoint annotation '%s' in ingress annotations", key)
			} else {
				if actualValue != expectedValue {
					t.Errorf("Unexpected value of the ingress annotation. Expected '%s' but got '%s'", expectedValue, actualValue)
				}
			}
		}
	}
}

func TestUsesEndpointAnnotationsForWorkspaceEndpointRoutes(t *testing.T) {
	infrastructure.InitializeForTesting(infrastructure.OpenShiftV4)

	mgr := &chev2.CheCluster{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "che",
			Namespace: "ns",
		},
		Spec: chev2.CheClusterSpec{
			Networking: chev2.CheClusterSpecNetworking{
				Hostname: "over.the.rainbow",
				Domain:   "down.on.earth",
				Annotations: map[string]string{
					"a": "b",
				},
			},
		},
	}

	_, _, objs := getSpecObjectsForManager(t, mgr, endpointAnnotationDevWorkspaceRouting(), userProfileSecret("username"))

	if len(objs.Routes) != 3 {
		t.Fatalf("Unexpected number of generated routes: %d", len(objs.Ingresses))
	}

	for _, route := range objs.Routes {
		if len(route.Annotations) != 4 {
			// 4 annotations - endpoint-name, component-name and 2 devfile endpoint annotations
			t.Fatalf("Unexpected number of annotations on the generated route: %d", len(route.Annotations))
		}

		for key, expectedValue := range devfileEndpointAnnotations {
			if actualValue, ok := route.Annotations[key]; !ok {
				t.Fatalf("Missing devfile endpoint annotation '%s' in route annotations", key)
			} else {
				if actualValue != expectedValue {
					t.Errorf("Unexpected value of the route annotation. Expected '%s' but got '%s'", expectedValue, actualValue)
				}
			}
		}
	}
}

func TestUsesEndpointServiceWithDiscoverableAttributeSetRoutes(t *testing.T) {
	infrastructure.InitializeForTesting(infrastructure.OpenShiftV4)

	mgr := &chev2.CheCluster{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "che",
			Namespace: "ns",
		},
		Spec: chev2.CheClusterSpec{
			Networking: chev2.CheClusterSpecNetworking{
				Hostname: "over.the.rainbow",
				Domain:   "down.on.earth",
			},
		},
	}
	dwr := discoverableEndpointDevWorkspaceRouting()

	_, _, objs := getSpecObjectsForManager(t, mgr, dwr, userProfileSecret("username"))

	if len(objs.Routes) != 3 {
		t.Fatalf("Unexpected number of generated routes: %d", len(objs.Ingresses))
	}

	for _, route := range objs.Routes {
		for _, endpoint := range dwr.Spec.Endpoints["m1"] {
			if route.Name == getEndpointExposingObjectName("m1", "wsid", int32(endpoint.TargetPort), endpoint.Name) {
				assert.NotNil(t, route.Spec.To.Name)

				actualServiceName := route.Spec.To.Name
				expectedServiceName := dwCommon.ServiceName("wsid")
				if endpoint.Attributes.GetBoolean(string(dwo.DiscoverableAttribute), nil) {
					// Discoverable routes use the endpoint-specific service instead of the common service
					expectedServiceName = dwCommon.EndpointName(endpoint.Name)
				}

				if actualServiceName != expectedServiceName {
					t.Errorf("Expected service to be '%s' but got '%s'", expectedServiceName, actualServiceName)
				}
			}
		}
	}
}

func TestUsesEndpointServiceWithDiscoverableAttributeSetIngresses(t *testing.T) {
	infrastructure.InitializeForTesting(infrastructure.Kubernetes)

	mgr := &chev2.CheCluster{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "che",
			Namespace: "ns",
		},
		Spec: chev2.CheClusterSpec{
			Networking: chev2.CheClusterSpecNetworking{
				Hostname: "over.the.rainbow",
				Domain:   "down.on.earth",
			},
		},
	}
	dwr := discoverableEndpointDevWorkspaceRouting()

	_, _, objs := getSpecObjectsForManager(t, mgr, dwr, userProfileSecret("username"))

	if len(objs.Ingresses) != 3 {
		t.Fatalf("Unexpected number of generated ingresses: %d", len(objs.Ingresses))
	}

	for _, ingress := range objs.Ingresses {
		for _, endpoint := range dwr.Spec.Endpoints["m1"] {
			if ingress.Name == getEndpointExposingObjectName("m1", "wsid", int32(endpoint.TargetPort), endpoint.Name) {
				assert.NotNil(t, ingress.Spec.Rules)
				assert.Len(t, ingress.Spec.Rules, 1)

				ingressRule := ingress.Spec.Rules[0]
				assert.NotNil(t, ingressRule.HTTP.Paths)
				assert.Len(t, ingressRule.HTTP.Paths, 1)

				path := ingressRule.HTTP.Paths[0]
				assert.NotNil(t, path.Backend.Service)

				actualServiceName := path.Backend.Service.Name
				expectedServiceName := dwCommon.ServiceName("wsid")
				if endpoint.Attributes.GetBoolean(string(dwo.DiscoverableAttribute), nil) {
					// Discoverable routes use the endpoint-specific service instead of the common service
					expectedServiceName = dwCommon.EndpointName(endpoint.Name)
				}

				if actualServiceName != expectedServiceName {
					t.Errorf("Expected service to be '%s' but got '%s'", expectedServiceName, actualServiceName)
				}
			}
		}
	}
}

func TestUsesCustomCertificateForWorkspaceEndpointIngresses(t *testing.T) {
	infrastructure.InitializeForTesting(infrastructure.Kubernetes)

	mgr := &chev2.CheCluster{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "che",
			Namespace: "ns",
		},
		Spec: chev2.CheClusterSpec{
			Networking: chev2.CheClusterSpecNetworking{
				TlsSecretName: "tlsSecret",
				Hostname:      "beyond.comprehension",
				Domain:        "almost.trivial",
			},
		},
	}

	cli, _, objs := getSpecObjectsForManager(t, mgr, subdomainDevWorkspaceRouting(), userProfileSecret("username"), &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "tlsSecret",
			Namespace: "ns",
		},
		Data: map[string][]byte{
			"tls.key": []byte("asdf"),
			"tls.crt": []byte("qwer"),
		},
	})

	if len(objs.Ingresses) != 3 {
		t.Fatalf("Unexpected number of generated ingresses: %d", len(objs.Ingresses))
	}

	ingress := objs.Ingresses[0]

	if len(ingress.Spec.TLS) != 1 {
		t.Fatalf("Unexpected number of TLS records on the ingress: %d", len(ingress.Spec.TLS))
	}

	if ingress.Spec.TLS[0].SecretName != "wsid-endpoints" {
		t.Errorf("Unexpected name of the TLS secret on the ingress: %s", ingress.Spec.TLS[0].SecretName)
	}

	if len(ingress.Spec.TLS[0].Hosts) != 1 {
		t.Fatalf("Unexpected number of host records on the TLS spec: %d", len(ingress.Spec.TLS[0].Hosts))
	}

	if ingress.Spec.TLS[0].Hosts[0] != "username-my-workspace-e1.almost.trivial" {
		t.Errorf("Unexpected host name of the TLS spec: %s", ingress.Spec.TLS[0].Hosts[0])
	}

	ingress = objs.Ingresses[1]

	if len(ingress.Spec.TLS) != 1 {
		t.Fatalf("Unexpected number of TLS records on the ingress: %d", len(ingress.Spec.TLS))
	}

	if ingress.Spec.TLS[0].SecretName != "wsid-endpoints" {
		t.Errorf("Unexpected name of the TLS secret on the ingress: %s", ingress.Spec.TLS[0].SecretName)
	}

	if len(ingress.Spec.TLS[0].Hosts) != 1 {
		t.Fatalf("Unexpected number of host records on the TLS spec: %d", len(ingress.Spec.TLS[0].Hosts))
	}

	if ingress.Spec.TLS[0].Hosts[0] != "username-my-workspace-e2.almost.trivial" {
		t.Errorf("Unexpected host name of the TLS spec: %s", ingress.Spec.TLS[0].Hosts[0])
	}

	ingress = objs.Ingresses[2]

	if len(ingress.Spec.TLS) != 0 {
		t.Fatalf("Unexpected number of TLS records on the ingress: %d", len(ingress.Spec.TLS))
	}

	tlsSecret := &corev1.Secret{}
	err := cli.Get(context.TODO(), types.NamespacedName{Name: "wsid-endpoints", Namespace: "ws"}, tlsSecret)

	assert.NoError(t, err)
	assert.NotEmpty(t, tlsSecret.OwnerReferences[0].Kind)
	assert.NotEmpty(t, tlsSecret.OwnerReferences[0].APIVersion)

}

func TestUsesCustomCertificateForWorkspaceEndpointRoutes(t *testing.T) {
	infrastructure.InitializeForTesting(infrastructure.OpenShiftV4)

	mgr := &chev2.CheCluster{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "che",
			Namespace: "ns",
		},
		Spec: chev2.CheClusterSpec{
			Networking: chev2.CheClusterSpecNetworking{
				Hostname:      "beyond.comprehension",
				TlsSecretName: "tlsSecret",
				Domain:        "almost.trivial",
			},
		},
	}

	_, _, objs := getSpecObjectsForManager(t, mgr, subdomainDevWorkspaceRouting(), userProfileSecret("username"), &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "tlsSecret",
			Namespace: "ns",
		},
		Data: map[string][]byte{
			"tls.key": []byte("asdf"),
			"tls.crt": []byte("qwer"),
		},
	})

	if len(objs.Routes) != 3 {
		t.Fatalf("Unexpected number of generated routes: %d", len(objs.Routes))
	}

	route := objs.Routes[0]

	if route.Spec.TLS.Certificate != "qwer" {
		t.Errorf("Unexpected name of the TLS certificate on the route: %s", route.Spec.TLS.Certificate)
	}

	if route.Spec.TLS.Key != "asdf" {
		t.Errorf("Unexpected key of TLS spec: %s", route.Spec.TLS.Key)
	}

	route = objs.Routes[1]

	if route.Spec.TLS.Certificate != "qwer" {
		t.Errorf("Unexpected name of the TLS certificate on the route: %s", route.Spec.TLS.Certificate)
	}

	if route.Spec.TLS.Key != "asdf" {
		t.Errorf("Unexpected key of TLS spec: %s", route.Spec.TLS.Key)
	}

	route = objs.Routes[2]

	if route.Spec.TLS != nil {
		t.Errorf("Unexpected TLS on the route: %s", route.Spec.TLS)
	}
}

func TestOverrideGatewayContainerProvisioning(t *testing.T) {
	overrideMemoryRequest := resource.MustParse("128Mi")
	overrideCpuRequest := resource.MustParse("1")
	overrideMemoryLimit := resource.MustParse("228Mi")
	overrideCpuLimit := resource.MustParse("2")

	cheCluster := &chev2.CheCluster{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: "eclipse-che",
			Name:      "eclipse-che",
		},
		Spec: chev2.CheClusterSpec{
			Networking: chev2.CheClusterSpecNetworking{
				Hostname: "test.hostname",
				Domain:   "test.domain",
			},
			DevEnvironments: chev2.CheClusterDevEnvironments{
				GatewayContainer: &chev2.Container{
					Resources: &chev2.ResourceRequirements{
						Requests: &chev2.ResourceList{
							Memory: &overrideMemoryRequest,
							Cpu:    &overrideCpuRequest,
						},
						Limits: &chev2.ResourceList{
							Memory: &overrideMemoryLimit,
							Cpu:    &overrideCpuLimit,
						},
					},
				},
			},
		},
	}

	cheCtx := test.NewCtxBuilder().WithCheCluster(cheCluster).Build()
	scheme := cheCtx.ClusterAPI.Scheme
	cl := cheCtx.ClusterAPI.Client

	cheSolver := &CheRoutingSolver{client: cl, scheme: scheme}
	objs := &solvers.RoutingObjects{}

	routing := &dwo.DevWorkspaceRouting{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "routing",
			Namespace: "ws",
		},
		Spec: dwo.DevWorkspaceRoutingSpec{
			DevWorkspaceId: "wsid",
		},
	}

	err := cheSolver.provisionPodAdditions(objs, cheCluster, routing)
	assert.NoError(t, err)

	assert.Equal(t, overrideCpuRequest.String(), objs.PodAdditions.Containers[0].Resources.Requests.Cpu().String())
	assert.Equal(t, overrideMemoryRequest.String(), objs.PodAdditions.Containers[0].Resources.Requests.Memory().String())
	assert.Equal(t, overrideCpuLimit.String(), objs.PodAdditions.Containers[0].Resources.Limits.Cpu().String())
	assert.Equal(t, overrideMemoryLimit.String(), objs.PodAdditions.Containers[0].Resources.Limits.Memory().String())
}

func TestOverridePartialLimitsGatewayContainerProvisioning(t *testing.T) {
	overrideMemoryRequest := resource.MustParse("0")
	overrideCpuRequest := resource.MustParse("0")
	defaultMemoryLimit := resource.MustParse(constants.DefaultGatewayMemoryLimit)

	cheCluster := &chev2.CheCluster{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: "eclipse-che",
			Name:      "eclipse-che",
		},
		Spec: chev2.CheClusterSpec{
			Networking: chev2.CheClusterSpecNetworking{
				Hostname: "test.hostname",
				Domain:   "test.domain",
			},
			DevEnvironments: chev2.CheClusterDevEnvironments{
				GatewayContainer: &chev2.Container{
					Resources: &chev2.ResourceRequirements{
						Requests: &chev2.ResourceList{
							Memory: &overrideMemoryRequest,
							Cpu:    &overrideCpuRequest,
						},
					},
				},
			},
		},
	}

	cheCtx := test.NewCtxBuilder().WithCheCluster(cheCluster).Build()
	scheme := cheCtx.ClusterAPI.Scheme
	cl := cheCtx.ClusterAPI.Client

	cheSolver := &CheRoutingSolver{client: cl, scheme: scheme}
	objs := &solvers.RoutingObjects{}

	routing := &dwo.DevWorkspaceRouting{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "routing",
			Namespace: "ws",
		},
		Spec: dwo.DevWorkspaceRoutingSpec{
			DevWorkspaceId: "wsid",
		},
	}

	err := cheSolver.provisionPodAdditions(objs, cheCluster, routing)
	assert.NoError(t, err)

	assert.Equal(t, overrideCpuRequest.String(), objs.PodAdditions.Containers[0].Resources.Requests.Cpu().String())
	assert.Equal(t, overrideMemoryRequest.String(), objs.PodAdditions.Containers[0].Resources.Requests.Memory().String())
	assert.Empty(t, objs.PodAdditions.Containers[0].Resources.Limits[corev1.ResourceCPU])
	assert.Equal(t, defaultMemoryLimit.String(), objs.PodAdditions.Containers[0].Resources.Limits.Memory().String())
}

func TestOverrideGatewayEmptyContainerProvisioning(t *testing.T) {
	overrideMemoryRequest := resource.MustParse("0")
	overrideCpuRequest := resource.MustParse("0")
	overrideMemoryLimit := resource.MustParse("0")
	overrideCpuLimit := resource.MustParse("0")

	cheCluster := &chev2.CheCluster{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: "eclipse-che",
			Name:      "eclipse-che",
		},
		Spec: chev2.CheClusterSpec{
			Networking: chev2.CheClusterSpecNetworking{
				Hostname: "test.hostname",
				Domain:   "test.domain",
			},
			DevEnvironments: chev2.CheClusterDevEnvironments{
				GatewayContainer: &chev2.Container{
					Resources: &chev2.ResourceRequirements{
						Requests: &chev2.ResourceList{
							Memory: &overrideMemoryRequest,
							Cpu:    &overrideCpuRequest,
						},
						Limits: &chev2.ResourceList{
							Memory: &overrideMemoryLimit,
							Cpu:    &overrideCpuLimit,
						},
					},
				},
			},
		},
	}

	cheCtx := test.NewCtxBuilder().WithCheCluster(cheCluster).Build()
	scheme := cheCtx.ClusterAPI.Scheme
	cl := cheCtx.ClusterAPI.Client

	cheSolver := &CheRoutingSolver{client: cl, scheme: scheme}
	objs := &solvers.RoutingObjects{}

	routing := &dwo.DevWorkspaceRouting{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "routing",
			Namespace: "ws",
		},
		Spec: dwo.DevWorkspaceRoutingSpec{
			DevWorkspaceId: "wsid",
		},
	}

	err := cheSolver.provisionPodAdditions(objs, cheCluster, routing)
	assert.NoError(t, err)

	assert.Equal(t, overrideCpuRequest.String(), objs.PodAdditions.Containers[0].Resources.Requests.Cpu().String())
	assert.Equal(t, overrideMemoryRequest.String(), objs.PodAdditions.Containers[0].Resources.Requests.Memory().String())
	assert.Equal(t, overrideCpuLimit.String(), objs.PodAdditions.Containers[0].Resources.Limits.Cpu().String())
	assert.Equal(t, overrideMemoryLimit.String(), objs.PodAdditions.Containers[0].Resources.Limits.Memory().String())
}

func TestDefaultGatewayContainerProvisioning(t *testing.T) {
	defaultMemoryRequest := resource.MustParse(constants.DefaultGatewayMemoryRequest)
	defaultCpuRequest := resource.MustParse(constants.DefaultGatewayCpuRequest)
	defaultMemoryLimit := resource.MustParse(constants.DefaultGatewayMemoryLimit)

	cheCluster := &chev2.CheCluster{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: "eclipse-che",
			Name:      "eclipse-che",
		},
		Spec: chev2.CheClusterSpec{
			Networking: chev2.CheClusterSpecNetworking{
				Hostname: "test.hostname",
				Domain:   "test.domain",
			},
		},
	}

	cheCtx := test.NewCtxBuilder().WithCheCluster(cheCluster).Build()
	scheme := cheCtx.ClusterAPI.Scheme
	cl := cheCtx.ClusterAPI.Client

	cheSolver := &CheRoutingSolver{client: cl, scheme: scheme}
	objs := &solvers.RoutingObjects{}

	routing := &dwo.DevWorkspaceRouting{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "routing",
			Namespace: "ws",
		},
		Spec: dwo.DevWorkspaceRoutingSpec{
			DevWorkspaceId: "wsid",
		},
	}

	err := cheSolver.provisionPodAdditions(objs, cheCluster, routing)
	assert.NoError(t, err)

	assert.Equal(t, defaultCpuRequest.String(), objs.PodAdditions.Containers[0].Resources.Requests.Cpu().String())
	assert.Equal(t, defaultMemoryRequest.String(), objs.PodAdditions.Containers[0].Resources.Requests.Memory().String())
	assert.Empty(t, objs.PodAdditions.Containers[0].Resources.Limits[corev1.ResourceCPU])
	assert.Equal(t, defaultMemoryLimit.String(), objs.PodAdditions.Containers[0].Resources.Limits.Memory().String())
}

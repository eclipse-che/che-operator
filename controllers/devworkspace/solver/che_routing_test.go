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
	"github.com/eclipse-che/che-operator/pkg/common/utils"
	"github.com/stretchr/testify/assert"

	dwCommon "github.com/devfile/devworkspace-operator/pkg/common"
	dwConstants "github.com/devfile/devworkspace-operator/pkg/constants"
	chev2 "github.com/eclipse-che/che-operator/api/v2"
	"github.com/eclipse-che/che-operator/pkg/common/clusterapi"
	"github.com/eclipse-che/che-operator/pkg/common/constants"
	"github.com/eclipse-che/che-operator/pkg/common/infrastructure"
	"github.com/eclipse-che/che-operator/pkg/common/test"
	"github.com/eclipse-che/che-operator/pkg/deploy/gateway"
	corev1 "k8s.io/api/core/v1"
	apiext "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/intstr"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/yaml"
)

var (
	devfileEndpointAnnotations = map[string]string{"annotation-1": "value-1", "annotation-2": "value-2"}
)

func getSpecObjectsForManager(t *testing.T, mgr *chev2.CheCluster, routing *dwo.DevWorkspaceRouting, additionalInitialObjects ...client.Object) (client.Client, solvers.RoutingSolver, solvers.RoutingObjects) {
	cheCtx := test.NewCheContextBuilder().
		WithCheCluster(mgr).
		WithObjects(routing).
		WithObjects(additionalInitialObjects...).
		Build()

	cl := cheCtx.ClusterAPI.Client
	scheme := cheCtx.ClusterAPI.Scheme

	solver, err := Getter().GetSolver(cl, "che")
	if err != nil {
		t.Fatal(err)
	}

	meta := solvers.DevWorkspaceMetadata{
		DevWorkspaceId:         routing.Spec.DevWorkspaceId,
		DevWorkspaceName:       routing.OwnerReferences[0].Name,
		DevWorkspaceRoutingUID: routing.UID,
		Namespace:              routing.GetNamespace(),
		PodSelector:            routing.Spec.PodSelector,
	}

	objs, err := getSpecObjectsWithTokenSecret(cl, solver, routing, meta)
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
	cheCtx := test.NewCheContextBuilder().
		WithCheCluster(mgr).
		WithObjects(routing).
		WithObjects(additionalInitialObjects...).
		Build()

	scheme := cheCtx.ClusterAPI.Scheme
	cl := cheCtx.ClusterAPI.Client

	solver, err := Getter().GetSolver(cl, "che")
	if err != nil {
		t.Fatal(err)
	}

	return cl, scheme, solver
}

func getSpecObjectsWithTokenSecret(
	cl client.Client,
	solver solvers.RoutingSolver,
	routing *dwo.DevWorkspaceRouting,
	meta solvers.DevWorkspaceMetadata,
) (solvers.RoutingObjects, error) {
	objs, err := solver.GetSpecObjects(context.Background(), routing, meta)

	var notReady *solvers.RoutingNotReady
	if !errors.As(err, &notReady) {
		return objs, err
	}

	secret := &corev1.Secret{}
	secretKey := types.NamespacedName{Name: getOAuthProxyTokenSecretName(routing), Namespace: routing.Namespace}
	if err := cl.Get(context.TODO(), secretKey, secret); err != nil {
		return objs, err
	}

	secret.Data = map[string][]byte{"token": []byte("token")}
	if err := cl.Update(context.TODO(), secret); err != nil {
		return objs, err
	}

	return solver.GetSpecObjects(context.Background(), routing, meta)
}

// assertSecurePodAdditions checks that both the gateway and the oauth-proxy are added to the workspace pod.
func assertSecurePodAdditions(t *testing.T, routing *dwo.DevWorkspaceRouting, objs solvers.RoutingObjects) {
	if assert.Len(t, objs.PodAdditions.Containers, 2) {
		assert.Equal(t, wsGatewayName, objs.PodAdditions.Containers[0].Name)
		assert.Equal(t, "oauth-proxy", objs.PodAdditions.Containers[1].Name)
		// the secure endpoint of the test routings runs its app on 9999 and the oauth-proxy
		// listens on the port set by the oauthProxyPort attribute (4180), forwarding
		// authenticated requests to the app
		assert.Contains(t, objs.PodAdditions.Containers[1].Args[0], "--http-address=:4180")
		assert.Contains(t, objs.PodAdditions.Containers[1].Args[0], "--upstream=http://127.0.0.1:9999")
		assert.Contains(t, objs.PodAdditions.Containers[1].Args[0],
			"--client-id='system:serviceaccount:"+routing.Namespace+":"+getOAuthProxyServiceAccountName(routing)+"'")
		// the authorization.openshift.io/v1 wire format names the API group field 'resourceAPIGroup';
		// a 'group' key would be silently ignored, so the review would check the core group instead
		// and deny non-admin users
		assert.Contains(t, objs.PodAdditions.Containers[1].Args[0],
			`\"resourceAPIGroup\":\"workspace.devfile.io\"`)

		assert.Equal(t, int32(4180), objs.PodAdditions.Containers[1].Ports[0].ContainerPort)
	}

	if assert.Len(t, objs.PodAdditions.Volumes, 2) {
		assert.Equal(t, wsGatewayName, objs.PodAdditions.Volumes[0].Name)
		assert.Equal(t, "oauth-client-token", objs.PodAdditions.Volumes[1].Name)
		assert.Equal(t, getOAuthProxyTokenSecretName(routing), objs.PodAdditions.Volumes[1].Secret.SecretName)
	}
}

// assertOAuthProxyServiceAccount checks that the ServiceAccount used as the OAuth client of the
// oauth-proxy sidecar is provisioned together with its token secret, and that it registers
// the secure endpoint routes as OAuth redirect references.
func assertOAuthProxyServiceAccount(t *testing.T, cl client.Client, routing *dwo.DevWorkspaceRouting, objs solvers.RoutingObjects) {
	sa := &corev1.ServiceAccount{}
	err := cl.Get(context.TODO(), types.NamespacedName{
		Name:      getOAuthProxyServiceAccountName(routing),
		Namespace: routing.Namespace,
	}, sa)
	if assert.NoError(t, err) {
		assert.Equal(t, routing.Spec.DevWorkspaceId, sa.Labels[dwConstants.DevWorkspaceIDLabel])

		// the ServiceAccount is removed automatically with the DevWorkspaceRouting
		assert.Len(t, sa.OwnerReferences, 1)
		assert.Equal(t, routing.Name, sa.OwnerReferences[0].Name)
	}

	secret := &corev1.Secret{}
	err = cl.Get(context.TODO(), types.NamespacedName{
		Name:      getOAuthProxyTokenSecretName(routing),
		Namespace: routing.Namespace,
	}, secret)
	if assert.NoError(t, err) {
		assert.Equal(t, corev1.SecretTypeServiceAccountToken, secret.Type)
		assert.Equal(t, getOAuthProxyServiceAccountName(routing), secret.Annotations["kubernetes.io/service-account.name"])

		// the secret is removed automatically with the DevWorkspaceRouting
		assert.Len(t, secret.OwnerReferences, 1)
		assert.Equal(t, routing.Name, secret.OwnerReferences[0].Name)
	}

	// every route of a secure endpoint must be registered as an OAuth redirect reference
	// by its actual Route name, resolvable among the routes the solver has provisioned
	proxyRoutes := getOAuthProxyRoutes(routing, objs.Routes)
	assert.NotEmpty(t, proxyRoutes)
	provisionedRouteNames := map[string]bool{}
	for i := range objs.Routes {
		provisionedRouteNames[objs.Routes[i].Name] = true
	}

	for routeName, port := range proxyRoutes {
		if assert.Contains(t, provisionedRouteNames, routeName,
			"redirect reference must use a provisioned Route name, not the endpoint name") {
			// the redirect reference annotation is keyed by the Route target port
			annotation := oauthRedirectReferenceAnnotationPrefix + port
			reference := sa.Annotations[annotation]
			if assert.Contains(t, sa.Annotations, annotation) {
				assert.Contains(t, reference, fmt.Sprintf(`"name":"%s"`, routeName))
			}
		}
	}
}

// assertGatewayOnlyPodAdditions checks that only the gateway is added to the workspace pod.
func assertGatewayOnlyPodAdditions(t *testing.T, objs solvers.RoutingObjects) {
	if assert.Len(t, objs.PodAdditions.Containers, 1) {
		assert.Equal(t, wsGatewayName, objs.PodAdditions.Containers[0].Name)
	}

	if assert.Len(t, objs.PodAdditions.Volumes, 1) {
		assert.Equal(t, wsGatewayName, objs.PodAdditions.Volumes[0].Name)
	}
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
		clusterapi.Get().NonCachingClient = serviceGetErrorClient{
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
	t.Run("foreign Service conflict", func(t *testing.T) {
		test.StartOn(infrastructure.Kubernetes)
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
		test.StartOn(infrastructure.Kubernetes)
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
		test.StartOn(infrastructure.Kubernetes)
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
		test.StartOn(infrastructure.Kubernetes)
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
			test.StartOn(tc.infra)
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
					route, err := findRouteForEndpoint("m1", endpoint, &objs, routing.Spec.DevWorkspaceId)
					if assert.NoError(t, err, "Route missing for endpoint %s", endpoint.Name) {
						assert.Equal(t, expectedServiceName, route.Spec.To.Name)
						assert.Equal(t, endpoint.TargetPort, route.Spec.Port.TargetPort.IntValue())
					}
				} else {
					ingress, err := findIngressForEndpoint("m1", endpoint, &objs)
					if assert.NoError(t, err, "Ingress missing for endpoint %s", endpoint.Name) {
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
						TargetPort: 8888,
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
						Attributes: dwo.Attributes{
							oauthProxyPortAttributeName: apiext.JSON{Raw: []byte("\"4180\"")},
						},
					},
					{
						Name:       "e3",
						TargetPort: 8888,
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
						TargetPort:  8888,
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
						TargetPort:  8888,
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
							// the listen port of the oauth-proxy sidecar is overridden
							// to make sure the attribute is honored
							oauthProxyPortAttributeName: apiext.JSON{Raw: []byte("\"9443\"")},
						},
					},
					{
						Name:       "e3",
						TargetPort: 8888,
						Exposure:   dwo.PublicEndpointExposure,
						Protocol:   "https",
						Path:       "/3.js",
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
	test.StartOn(infrastructure.Kubernetes)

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
		// e2 endpoint is secure, but it is served through the gateway, so the oauth-proxy is not needed
		assertGatewayOnlyPodAdditions(t, objs)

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
	test.StartOn(infrastructure.Kubernetes)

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
	test.StartOn(infrastructure.OpenShiftV4)

	cl, _, objs := getSpecObjects(t, relocatableDevWorkspaceRouting())

	assert.Empty(t, objs.Ingresses)
	assert.Empty(t, objs.Routes)

	t.Run("testPodAdditions", func(t *testing.T) {
		// e2 endpoint is secure, but it is served through the gateway, so the oauth-proxy is not needed
		assertGatewayOnlyPodAdditions(t, objs)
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
	test.StartOn(infrastructure.OpenShiftV4)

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
	test.StartOn(infrastructure.OpenShiftV4)

	wsid := "wsid123"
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
	test.StartOn(infrastructure.OpenShiftV4)

	wsid := "wsid123"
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
		test.StartOn(infra)

		routing := subdomainDevWorkspaceRouting()
		cl, _, objs := getSpecObjects(t, routing)

		t.Run("testPodAdditions", func(t *testing.T) {
			if infra == infrastructure.OpenShiftV4 {
				// e2 endpoint is secure, so the oauth-proxy is added next to the gateway
				assertSecurePodAdditions(t, routing, objs)
			} else {
				// the oauth-proxy sidecar is OpenShift-only, so only the gateway is added
				assertGatewayOnlyPodAdditions(t, objs)
			}
		})

		if infra == infrastructure.OpenShiftV4 {
			t.Run("testOAuthProxyServiceAccount", func(t *testing.T) {
				assertOAuthProxyServiceAccount(t, cl, routing, objs)
			})
		}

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
		test.StartOn(infra)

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
			if infra == infrastructure.OpenShiftV4 {
				// e2 endpoint is secure, so the oauth-proxy is added next to the gateway
				assertSecurePodAdditions(t, subdomainDevWorkspaceRouting(), objs)
			} else {
				// the oauth-proxy sidecar is OpenShift-only, so only the gateway is added
				assertGatewayOnlyPodAdditions(t, objs)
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
	test.StartOn(infrastructure.Kubernetes)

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
	test.StartOn(infrastructure.Kubernetes)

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
	test.StartOn(infrastructure.Kubernetes)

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
	test.StartOn(infrastructure.Kubernetes)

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
	test.StartOn(infrastructure.Kubernetes)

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
	test.StartOn(infrastructure.Kubernetes)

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
	test.StartOn(infrastructure.Kubernetes)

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
	test.StartOn(infrastructure.Kubernetes)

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
	test.StartOn(infrastructure.Kubernetes)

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
	test.StartOn(infrastructure.Kubernetes)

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
	test.StartOn(infrastructure.Kubernetes)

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
	test.StartOn(infrastructure.OpenShiftV4)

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
	test.StartOn(infrastructure.OpenShiftV4)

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
			_, exposedPort, err := endpointServicePort(endpoint)
			assert.NoError(t, err)

			if route.Name == getEndpointExposingObjectName("m1", "wsid", exposedPort, endpoint.Name) {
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

				// secure endpoints are served by the oauth-proxy sidecar, so their routes
				// target the sidecar listen port instead of the endpoint targetPort
				assert.Equal(t, exposedPort, int32(route.Spec.Port.TargetPort.IntValue()))

				// the Service the route points to must forward to the pod port the route targets,
				// otherwise the router has no backend for it
				targetService := utils.Find(objs.Services, func(service corev1.Service) bool { return service.Name == actualServiceName })

				if assert.NotNil(t, targetService, "route target Service %s not found", actualServiceName) {
					assert.True(t, forwardsToPort(targetService, exposedPort),
						"Service %s must forward to port %d targeted by route %s", actualServiceName, exposedPort, route.Name)

					if endpoint.Attributes.GetBoolean(string(dwo.DiscoverableAttribute), nil) {
						// discoverable endpoints stay reachable in-cluster on their targetPort
						assert.True(t, containPort(targetService, int32(endpoint.TargetPort)))

						// a secure endpoint must not be reachable through its Service without
						// passing the oauth-proxy
						if endpoint.Secure {
							assert.False(t, forwardsToPort(targetService, int32(endpoint.TargetPort)),
								"Service %s must not forward to the secure application port %d", actualServiceName, endpoint.TargetPort)
						}
					}
				}
			}
		}
	}
}

// forwardsToPort returns true if the Service forwards any of its ports to the given pod port.
func forwardsToPort(service *corev1.Service, podPort int32) bool {
	for _, p := range service.Spec.Ports {
		if p.TargetPort.IntValue() == int(podPort) {
			return true
		}
	}

	return false
}

func TestSecureEndpointServedByOAuthProxyThroughDiscoverableService(t *testing.T) {
	test.StartOn(infrastructure.OpenShiftV4)

	dwr := discoverableEndpointDevWorkspaceRouting()
	_, _, objs := getSpecObjectsForManager(t, &chev2.CheCluster{
		ObjectMeta: metav1.ObjectMeta{Name: "che", Namespace: "ns"},
		Spec: chev2.CheClusterSpec{
			Networking: chev2.CheClusterSpecNetworking{
				Hostname: "over.the.rainbow",
				Domain:   "down.on.earth",
			},
		},
	}, dwr, userProfileSecret("username"))

	var e2Service *corev1.Service
	for i := range objs.Services {
		if objs.Services[i].Name == dwCommon.EndpointName("e2") {
			e2Service = &objs.Services[i]
		}
	}

	if assert.NotNil(t, e2Service) {
		// the Service must expose the oauth-proxy listen port 9443, otherwise the Route
		// targeting it has no backend and the router returns 503
		assert.True(t, containPort(e2Service, 9443),
			"Service %s must expose the oauth-proxy listen port 9443 targeted by the Route", e2Service.Name)

		// the port in-cluster clients discovered keeps the endpoint targetPort 9999 as its
		// number, but forwards it to the oauth-proxy instead of the application
		assert.ElementsMatch(t, []corev1.ServicePort{
			{Name: "e2", Protocol: corev1.ProtocolTCP, Port: 9999, TargetPort: intstr.FromInt32(9443)},
			{Name: "oauth-proxy-9443", Protocol: corev1.ProtocolTCP, Port: 9443, TargetPort: intstr.FromInt32(9443)},
		}, e2Service.Spec.Ports)
	}

	for _, e := range dwr.Spec.Endpoints["m1"] {
		if e.Name == "e2" {
			route, err := findRouteForEndpoint("m1", e, &objs, dwr.Spec.DevWorkspaceId)
			if !assert.NoError(t, err) {
				return
			}
			if assert.NotNil(t, route, "Route of the secure endpoint must be found to report its URL") {
				assert.Equal(t, dwCommon.EndpointName("e2"), route.Spec.To.Name)
				assert.Equal(t, 9443, route.Spec.Port.TargetPort.IntValue())

				// the Route targetPort must resolve to a Service port, not just to a pod port
				assert.True(t, containPort(e2Service, int32(route.Spec.Port.TargetPort.IntValue())),
					"Route target port %d must be exposed by Service %s", route.Spec.Port.TargetPort.IntValue(), route.Spec.To.Name)
			}
		}
	}
}

func TestSecureEndpointTargetPortKeptOnCommonService(t *testing.T) {
	test.StartOn(infrastructure.OpenShiftV4)

	dwr := subdomainDevWorkspaceRouting()
	_, _, objs := getSpecObjectsForManager(t, &chev2.CheCluster{
		ObjectMeta: metav1.ObjectMeta{Name: "che", Namespace: "ns"},
		Spec: chev2.CheClusterSpec{
			Networking: chev2.CheClusterSpecNetworking{
				Hostname: "over.the.rainbow",
				Domain:   "down.on.earth",
			},
		},
	}, dwr, userProfileSecret("username"))

	commonService := getCommonService(&objs, dwr.Spec.DevWorkspaceId)
	if !assert.NotNil(t, commonService) {
		return
	}

	// the common Service exposes the oauth-proxy listen port 4180 for the Route backend,
	// and keeps the endpoint targetPort 9999 for in-cluster clients, forwarding it to the
	// oauth-proxy instead of the application
	assert.True(t, containPort(commonService, 4180))
	assert.True(t, containPort(commonService, 9999))
	assert.False(t, forwardsToPort(commonService, 9999),
		"common Service must not forward to the secure application port 9999")
	assert.True(t, forwardsToPort(commonService, 4180))

	// only the ports of the secure endpoint are named after the oauth-proxy: the bare endpoint
	// name keeps the port in-cluster clients discovered, the "oauth-proxy-<port>" name marks the proxy
	// listen port; the e3 endpoint shares the targetPort 8888 with e1, so it adds no port
	assert.ElementsMatch(t, []corev1.ServicePort{
		{Name: "ws-route", Protocol: corev1.ProtocolTCP, Port: 3030, TargetPort: intstr.FromInt32(3030)},
		{Name: "e1", Protocol: corev1.ProtocolTCP, Port: 8888, TargetPort: intstr.FromInt32(8888)},
		{Name: "oauth-proxy-4180", Protocol: corev1.ProtocolTCP, Port: 4180, TargetPort: intstr.FromInt32(4180)},
		{Name: "e2", Protocol: corev1.ProtocolTCP, Port: 9999, TargetPort: intstr.FromInt32(4180)},
	}, commonService.Spec.Ports)
}

func TestSecureEndpointNotProxiedWithoutOpenShiftOAuth(t *testing.T) {
	type testCase struct {
		name         string
		infra        infrastructure.Type
		oauthEnabled bool
	}

	testCases := []testCase{
		{name: "Kubernetes", infra: infrastructure.Kubernetes, oauthEnabled: false},
		{name: "OpenShift without OAuth", infra: infrastructure.OpenShiftV4, oauthEnabled: false},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			test.StartOn(tc.infra)
			infrastructure.SetOpenShiftOAuthEnabledForTesting(tc.oauthEnabled)

			// e2 is secure and public and sets oauthProxyPort 4180, but without OpenShift OAuth
			// it must be exposed directly on its targetPort 9999, as before the feature
			routing := subdomainDevWorkspaceRouting()
			_, _, objs := getSpecObjects(t, routing)

			assertGatewayOnlyPodAdditions(t, objs)

			commonService := getCommonService(&objs, routing.Spec.DevWorkspaceId)
			if assert.NotNil(t, commonService) {
				assert.False(t, containPort(commonService, 4180))
				assert.True(t, forwardsToPort(commonService, 9999))
			}

			for _, e := range routing.Spec.Endpoints["m1"] {
				if e.Name != "e2" {
					continue
				}

				if tc.infra == infrastructure.OpenShiftV4 {
					route, err := findRouteForEndpoint("m1", e, &objs, routing.Spec.DevWorkspaceId)
					if !assert.NoError(t, err) {
						return
					}
					if assert.NotNil(t, route) {
						assert.Equal(t, 9999, route.Spec.Port.TargetPort.IntValue())
					}
				} else {
					ingress, err := findIngressForEndpoint("m1", e, &objs)
					if !assert.NoError(t, err) {
						return
					}
					if assert.NotNil(t, ingress) {
						backendPort := ingress.Spec.Rules[0].HTTP.Paths[0].Backend.Service.Port.Number
						assert.Equal(t, int32(9999), backendPort)
					}
				}
			}

			saKey := types.NamespacedName{Name: getOAuthProxyServiceAccountName(routing), Namespace: routing.Namespace}
			assert.NoError(t, test.ExpectNotFound(saKey, &corev1.ServiceAccount{}))

			secretKey := types.NamespacedName{Name: getOAuthProxyTokenSecretName(routing), Namespace: routing.Namespace}
			assert.NoError(t, test.ExpectNotFound(secretKey, &corev1.Secret{}))
		})
	}
}

func TestOAuthProxyServiceAccountRedirectReferencesFollowPortChange(t *testing.T) {
	test.StartOn(infrastructure.OpenShiftV4)

	routing := subdomainDevWorkspaceRouting()
	cl, solver, _ := getSpecObjects(t, routing)

	saKey := types.NamespacedName{Name: getOAuthProxyServiceAccountName(routing), Namespace: routing.Namespace}
	staleAnnotation := oauthRedirectReferenceAnnotationPrefix + "4180"
	newAnnotation := oauthRedirectReferenceAnnotationPrefix + "4181"
	foreignAnnotation := "example.com/foreign"

	sa := &corev1.ServiceAccount{}
	assert.NoError(t, cl.Get(context.TODO(), saKey, sa))
	assert.Contains(t, sa.Annotations, staleAnnotation)

	// annotations not owned by the solver must survive the redirect references update
	sa.Annotations[foreignAnnotation] = "value"
	assert.NoError(t, cl.Update(context.TODO(), sa))

	// move the oauth-proxy of the secure endpoint e2 to another port
	for i := range routing.Spec.Endpoints["m1"] {
		if routing.Spec.Endpoints["m1"][i].Name == "e2" {
			routing.Spec.Endpoints["m1"][i].Attributes[oauthProxyPortAttributeName] = apiext.JSON{Raw: []byte("\"4181\"")}
		}
	}

	objs, err := solver.GetSpecObjects(context.Background(), routing, solvers.DevWorkspaceMetadata{
		DevWorkspaceId: routing.Spec.DevWorkspaceId,
		Namespace:      routing.Namespace,
		PodSelector:    routing.Spec.PodSelector,
	})
	assert.NoError(t, err)

	sa = &corev1.ServiceAccount{}
	assert.NoError(t, cl.Get(context.TODO(), saKey, sa))

	// the redirect reference of the old port is pruned, so it can't be used as an OAuth
	// redirect target anymore, and the new port references the Route of the endpoint
	assert.NotContains(t, sa.Annotations, staleAnnotation)
	assert.Contains(t, sa.Annotations, newAnnotation)
	assert.Equal(t, "value", sa.Annotations[foreignAnnotation])

	proxyRoutes := getOAuthProxyRoutes(routing, objs.Routes)
	assert.Len(t, proxyRoutes, 1)
	for routeName, port := range proxyRoutes {
		assert.Equal(t, "4181", port)
		assert.Contains(t, sa.Annotations[newAnnotation], fmt.Sprintf(`"name":"%s"`, routeName))
	}
}

func TestUsesEndpointServiceWithDiscoverableAttributeSetIngresses(t *testing.T) {
	test.StartOn(infrastructure.Kubernetes)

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
	test.StartOn(infrastructure.Kubernetes)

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
	test.StartOn(infrastructure.OpenShiftV4)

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
	test.StartOn(infrastructure.OpenShiftV4)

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

	cheCtx := test.NewCheContextBuilder().WithCheCluster(cheCluster).Build()

	cheSolver := &CheRoutingSolver{clusterAPI: cheCtx.ClusterAPI}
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

	err := cheSolver.provisionPodAdditions(cheCtx, objs, routing)
	assert.NoError(t, err)

	assert.Equal(t, overrideCpuRequest.String(), objs.PodAdditions.Containers[0].Resources.Requests.Cpu().String())
	assert.Equal(t, overrideMemoryRequest.String(), objs.PodAdditions.Containers[0].Resources.Requests.Memory().String())
	assert.Equal(t, overrideCpuLimit.String(), objs.PodAdditions.Containers[0].Resources.Limits.Cpu().String())
	assert.Equal(t, overrideMemoryLimit.String(), objs.PodAdditions.Containers[0].Resources.Limits.Memory().String())
}

func TestOverridePartialLimitsGatewayContainerProvisioning(t *testing.T) {
	test.StartOn(infrastructure.OpenShiftV4)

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

	cheCtx := test.NewCheContextBuilder().WithCheCluster(cheCluster).Build()

	cheSolver := &CheRoutingSolver{clusterAPI: cheCtx.ClusterAPI}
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

	err := cheSolver.provisionPodAdditions(cheCtx, objs, routing)
	assert.NoError(t, err)

	assert.Equal(t, overrideCpuRequest.String(), objs.PodAdditions.Containers[0].Resources.Requests.Cpu().String())
	assert.Equal(t, overrideMemoryRequest.String(), objs.PodAdditions.Containers[0].Resources.Requests.Memory().String())
	assert.Empty(t, objs.PodAdditions.Containers[0].Resources.Limits[corev1.ResourceCPU])
	assert.Equal(t, defaultMemoryLimit.String(), objs.PodAdditions.Containers[0].Resources.Limits.Memory().String())
}

func TestOverrideGatewayEmptyContainerProvisioning(t *testing.T) {
	test.StartOn(infrastructure.OpenShiftV4)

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

	cheCtx := test.NewCheContextBuilder().WithCheCluster(cheCluster).Build()

	cheSolver := &CheRoutingSolver{clusterAPI: cheCtx.ClusterAPI}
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

	err := cheSolver.provisionPodAdditions(cheCtx, objs, routing)
	assert.NoError(t, err)

	assert.Equal(t, overrideCpuRequest.String(), objs.PodAdditions.Containers[0].Resources.Requests.Cpu().String())
	assert.Equal(t, overrideMemoryRequest.String(), objs.PodAdditions.Containers[0].Resources.Requests.Memory().String())
	assert.Equal(t, overrideCpuLimit.String(), objs.PodAdditions.Containers[0].Resources.Limits.Cpu().String())
	assert.Equal(t, overrideMemoryLimit.String(), objs.PodAdditions.Containers[0].Resources.Limits.Memory().String())
}

func TestDefaultGatewayContainerProvisioning(t *testing.T) {
	test.StartOn(infrastructure.OpenShiftV4)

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

	cheCtx := test.NewCheContextBuilder().WithCheCluster(cheCluster).Build()

	cheSolver := &CheRoutingSolver{clusterAPI: cheCtx.ClusterAPI}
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

	err := cheSolver.provisionPodAdditions(cheCtx, objs, routing)
	assert.NoError(t, err)

	assert.Equal(t, defaultCpuRequest.String(), objs.PodAdditions.Containers[0].Resources.Requests.Cpu().String())
	assert.Equal(t, defaultMemoryRequest.String(), objs.PodAdditions.Containers[0].Resources.Requests.Memory().String())
	assert.Empty(t, objs.PodAdditions.Containers[0].Resources.Limits[corev1.ResourceCPU])
	assert.Equal(t, defaultMemoryLimit.String(), objs.PodAdditions.Containers[0].Resources.Limits.Memory().String())
}

func TestOAuthProxyServiceAccountNotReadyWithoutRoute(t *testing.T) {
	test.StartOn(infrastructure.OpenShiftV4)

	routing := subdomainDevWorkspaceRouting()
	cheCtx := test.NewCheContextBuilder().WithObjects(routing).Build()
	cheSolver := &CheRoutingSolver{clusterAPI: cheCtx.ClusterAPI}

	// no Route has been provisioned for the secure endpoint
	err := cheSolver.provisionOAuthProxyServiceAccount(cheCtx, &solvers.RoutingObjects{}, routing)

	assert.ErrorContains(t, err, "failed to find Route for secure endpoint")

	saKey := types.NamespacedName{Name: getOAuthProxyServiceAccountName(routing), Namespace: routing.Namespace}
	assert.NoError(t, test.ExpectNotFound(saKey, &corev1.ServiceAccount{}))

	secretKey := types.NamespacedName{Name: getOAuthProxyTokenSecretName(routing), Namespace: routing.Namespace}
	assert.NoError(t, test.ExpectNotFound(secretKey, &corev1.Secret{}))
}

func TestSecureEndpointTargetPortSharedWithAnotherEndpoint(t *testing.T) {
	type testCase struct {
		name           string
		otherComponent string
		otherEndpoint  dwo.Endpoint
		// expectedReason is empty when the routing is expected to be valid
		expectedReason string
	}

	testCases := []testCase{
		{
			name:           "public endpoint",
			otherComponent: "m2",
			otherEndpoint:  dwo.Endpoint{Name: "e4", TargetPort: 9999, Exposure: dwo.PublicEndpointExposure},
			expectedReason: "targetPort 9999 is shared with the endpoint m2/e4",
		},
		{
			name:           "internal endpoint",
			otherComponent: "m2",
			otherEndpoint:  dwo.Endpoint{Name: "e4", TargetPort: 9999, Exposure: dwo.InternalEndpointExposure},
			expectedReason: "targetPort 9999 is shared with the endpoint m2/e4",
		},
		{
			name:           "endpoint not exposed",
			otherComponent: "m2",
			otherEndpoint:  dwo.Endpoint{Name: "e4", TargetPort: 9999, Exposure: dwo.NoneEndpointExposure},
		},
		{
			name:           "endpoint in the same component",
			otherComponent: "m1",
			otherEndpoint:  dwo.Endpoint{Name: "e5", TargetPort: 9999, Exposure: dwo.PublicEndpointExposure},
			expectedReason: "targetPort 9999 is shared with the endpoint m1/e5",
		},
		{
			name:           "endpoint with the same name in another component",
			otherComponent: "m2",
			otherEndpoint:  dwo.Endpoint{Name: "e2", TargetPort: 9999, Exposure: dwo.PublicEndpointExposure},
			expectedReason: "targetPort 9999 is shared with the endpoint m2/e2",
		},
		{
			// the gateway would route such an endpoint straight to the application
			name:           "endpoint with url rewrite supported",
			otherComponent: "m2",
			otherEndpoint: dwo.Endpoint{
				Name:       "e4",
				TargetPort: 9999,
				Exposure:   dwo.PublicEndpointExposure,
				Attributes: dwo.Attributes{
					urlRewriteSupportedEndpointAttributeName: apiext.JSON{Raw: []byte("\"true\"")},
				},
			},
			expectedReason: "targetPort 9999 is shared with the endpoint m2/e4",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			test.StartOn(infrastructure.OpenShiftV4)

			// e2 (component m1) is the secure endpoint on targetPort 9999; another endpoint sharing
			// that targetPort would, unless it isn't exposed, reach the application directly
			routing := subdomainDevWorkspaceRouting()
			routing.Spec.Endpoints[tc.otherComponent] = append(
				routing.Spec.Endpoints[tc.otherComponent],
				tc.otherEndpoint,
			)

			found, oauthProxyPort, upstreamPort, err := resolveOAuthProxyPorts(routing)
			if tc.expectedReason != "" {
				var invalid *solvers.RoutingInvalid
				if assert.ErrorAs(t, err, &invalid) {
					assert.Contains(t, invalid.Reason, tc.expectedReason)
				}
				assert.False(t, found)

				return
			}

			assert.NoError(t, err)
			assert.True(t, found)
			assert.Equal(t, int32(4180), oauthProxyPort)
			assert.Equal(t, int32(9999), upstreamPort)
		})
	}
}

func TestSecureEndpointTargetPortSameAsGatewayPort(t *testing.T) {
	test.StartOn(infrastructure.OpenShiftV4)

	// the common Service already exposes the gateway port, so the secure endpoint targetPort
	// would not be forwarded to the oauth-proxy
	routing := subdomainDevWorkspaceRouting()
	for i := range routing.Spec.Endpoints["m1"] {
		if routing.Spec.Endpoints["m1"][i].Name == "e2" {
			routing.Spec.Endpoints["m1"][i].TargetPort = wsGatewayPort
		}
	}

	found, _, _, err := resolveOAuthProxyPorts(routing)

	var invalid *solvers.RoutingInvalid
	if assert.ErrorAs(t, err, &invalid) {
		expectedReason := fmt.Sprintf("endpoint m1/e2: targetPort %d must differ from the port %d of the workspace gateway", wsGatewayPort, wsGatewayPort)
		assert.Contains(t, invalid.Reason, expectedReason)
	}
	assert.False(t, found)
}

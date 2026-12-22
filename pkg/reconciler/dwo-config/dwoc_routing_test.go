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
	"testing"

	"sigs.k8s.io/controller-runtime/pkg/client"

	controllerv1alpha1 "github.com/devfile/devworkspace-operator/apis/controller/v1alpha1"
	chev2 "github.com/eclipse-che/che-operator/api/v2"
	"github.com/eclipse-che/che-operator/pkg/common/chetypes"
	"github.com/eclipse-che/che-operator/pkg/deploy/tls"
	"github.com/stretchr/testify/assert"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestReconcileDevWorkspaceConfigTLSCertificateConfigmapRef(t *testing.T) {
	caBundleConfigMap := func(data map[string]string) *corev1.ConfigMap {
		return &corev1.ConfigMap{
			ObjectMeta: metav1.ObjectMeta{
				Name:      tls.CheMergedCABundleCertsCMName,
				Namespace: "eclipse-che",
			},
			Data: data,
		}
	}

	tlsCertificateConfigmapRef := func() *controllerv1alpha1.ConfigmapReference {
		return &controllerv1alpha1.ConfigmapReference{
			Name:      tls.CheMergedCABundleCertsCMName,
			Namespace: "eclipse-che",
		}
	}

	type testCase struct {
		name                  string
		existedObjects        []client.Object
		expectedRoutingConfig *controllerv1alpha1.RoutingConfig
	}

	testCases := []testCase{
		{
			name: "Create DevWorkspaceOperatorConfig with TLSCertificateConfigmapRef when CA bundle ConfigMap exists with data",
			existedObjects: []client.Object{
				caBundleConfigMap(map[string]string{"ca-bundle.crt": "certificate-data"}),
			},
			expectedRoutingConfig: &controllerv1alpha1.RoutingConfig{
				TLSCertificateConfigmapRef: tlsCertificateConfigmapRef(),
			},
		},
		{
			name: "Update existing DevWorkspaceOperatorConfig with TLSCertificateConfigmapRef when CA bundle ConfigMap exists with data",
			existedObjects: []client.Object{
				caBundleConfigMap(map[string]string{"ca-bundle.crt": "certificate-data"}),
				existingDWOC(&controllerv1alpha1.OperatorConfiguration{
					Routing: &controllerv1alpha1.RoutingConfig{DefaultRoutingClass: "che"},
				}),
			},
			expectedRoutingConfig: &controllerv1alpha1.RoutingConfig{
				DefaultRoutingClass:        "che",
				TLSCertificateConfigmapRef: tlsCertificateConfigmapRef(),
			},
		},
		{
			name:                  "Do not set TLSCertificateConfigmapRef when CA bundle ConfigMap does not exist",
			expectedRoutingConfig: nil,
		},
		{
			name: "Do not set TLSCertificateConfigmapRef when CA bundle ConfigMap exists but has no data",
			existedObjects: []client.Object{
				caBundleConfigMap(map[string]string{}),
			},
			expectedRoutingConfig: nil,
		},
		{
			name: "Clear TLSCertificateConfigmapRef when CA bundle ConfigMap is removed",
			existedObjects: []client.Object{
				existingDWOC(&controllerv1alpha1.OperatorConfiguration{
					Routing: &controllerv1alpha1.RoutingConfig{TLSCertificateConfigmapRef: tlsCertificateConfigmapRef()},
				}),
			},
			expectedRoutingConfig: &controllerv1alpha1.RoutingConfig{},
		},
		{
			name: "Clear TLSCertificateConfigmapRef when CA bundle ConfigMap data is emptied",
			existedObjects: []client.Object{
				caBundleConfigMap(map[string]string{}),
				existingDWOC(&controllerv1alpha1.OperatorConfiguration{
					Routing: &controllerv1alpha1.RoutingConfig{TLSCertificateConfigmapRef: tlsCertificateConfigmapRef()},
				}),
			},
			expectedRoutingConfig: &controllerv1alpha1.RoutingConfig{},
		},
		{
			name: "Re-reconcile is stable when TLSCertificateConfigmapRef already matches",
			existedObjects: []client.Object{
				caBundleConfigMap(map[string]string{"ca-bundle.crt": "certificate-data"}),
				existingDWOC(&controllerv1alpha1.OperatorConfiguration{
					Routing: &controllerv1alpha1.RoutingConfig{TLSCertificateConfigmapRef: tlsCertificateConfigmapRef()},
				}),
			},
			expectedRoutingConfig: &controllerv1alpha1.RoutingConfig{
				TLSCertificateConfigmapRef: tlsCertificateConfigmapRef(),
			},
		},
		{
			name: "Clear TLSCertificateConfigmapRef while preserving other routing config",
			existedObjects: []client.Object{
				existingDWOC(&controllerv1alpha1.OperatorConfiguration{
					Routing: &controllerv1alpha1.RoutingConfig{
						DefaultRoutingClass:        "che",
						TLSCertificateConfigmapRef: tlsCertificateConfigmapRef(),
					},
				}),
			},
			expectedRoutingConfig: &controllerv1alpha1.RoutingConfig{DefaultRoutingClass: "che"},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			config := reconcileDWOC(t, &chev2.CheCluster{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "eclipse-che",
					Namespace: "eclipse-che",
				},
				Spec: chev2.CheClusterSpec{},
			}, nil, testCase.existedObjects...)

			assert.Equal(t, testCase.expectedRoutingConfig, config.Routing)
		})
	}
}

func TestReconcileDevWorkspaceConfigProxyAndTLSComposition(t *testing.T) {
	caBundleConfigMap := func() *corev1.ConfigMap {
		return &corev1.ConfigMap{
			ObjectMeta: metav1.ObjectMeta{
				Name:      tls.CheMergedCABundleCertsCMName,
				Namespace: "eclipse-che",
			},
			Data: map[string]string{"ca-bundle.crt": "certificate-data"},
		}
	}

	tlsCertificateConfigmapRef := &controllerv1alpha1.ConfigmapReference{
		Name:      tls.CheMergedCABundleCertsCMName,
		Namespace: "eclipse-che",
	}

	emptyProxyConfig := &controllerv1alpha1.Proxy{
		HttpProxy:  new(""),
		HttpsProxy: new(""),
		NoProxy:    new(""),
	}

	type testCase struct {
		name                  string
		existedObjects        []client.Object
		httpProxy             string
		httpsProxy            string
		expectedRoutingConfig *controllerv1alpha1.RoutingConfig
	}

	testCases := []testCase{
		{
			name: "Both proxy and TLS certificate configmap ref are set on RoutingConfig",
			existedObjects: []client.Object{
				caBundleConfigMap(),
			},
			httpProxy:  "http://proxy.example.com:3128",
			httpsProxy: "https://proxy.example.com:3128",
			expectedRoutingConfig: &controllerv1alpha1.RoutingConfig{
				TLSCertificateConfigmapRef: tlsCertificateConfigmapRef,
				ProxyConfig:                emptyProxyConfig,
			},
		},
		{
			name:       "Proxy set without TLS certificate configmap does not clobber routing",
			httpProxy:  "http://proxy.example.com:3128",
			httpsProxy: "https://proxy.example.com:3128",
			expectedRoutingConfig: &controllerv1alpha1.RoutingConfig{
				ProxyConfig: emptyProxyConfig,
			},
		},
		{
			name: "TLS certificate configmap ref set without proxy does not clobber routing",
			existedObjects: []client.Object{
				caBundleConfigMap(),
			},
			expectedRoutingConfig: &controllerv1alpha1.RoutingConfig{
				TLSCertificateConfigmapRef: tlsCertificateConfigmapRef,
			},
		},
		{
			name: "Both proxy and TLS compose with existing routing config",
			existedObjects: []client.Object{
				caBundleConfigMap(),
				existingDWOC(&controllerv1alpha1.OperatorConfiguration{
					Routing: &controllerv1alpha1.RoutingConfig{DefaultRoutingClass: "che"},
				}),
			},
			httpProxy:  "http://proxy.example.com:3128",
			httpsProxy: "https://proxy.example.com:3128",
			expectedRoutingConfig: &controllerv1alpha1.RoutingConfig{
				DefaultRoutingClass:        "che",
				TLSCertificateConfigmapRef: tlsCertificateConfigmapRef,
				ProxyConfig:                emptyProxyConfig,
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			config := reconcileDWOC(t, &chev2.CheCluster{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "eclipse-che",
					Namespace: "eclipse-che",
				},
				Spec: chev2.CheClusterSpec{},
			}, func(cheCtx *chetypes.CheContext) {
				cheCtx.Proxy.HttpProxy = testCase.httpProxy
				cheCtx.Proxy.HttpsProxy = testCase.httpsProxy
			}, testCase.existedObjects...)

			assert.Equal(t, testCase.expectedRoutingConfig, config.Routing)
		})
	}
}

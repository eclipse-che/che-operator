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

	controllerv1alpha1 "github.com/devfile/devworkspace-operator/apis/controller/v1alpha1"
	chev2 "github.com/eclipse-che/che-operator/api/v2"
	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	v1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func TestReconcileDevWorkspaceProjectCloneConfig(t *testing.T) {
	testMemLimit := resource.MustParse("2Gi")
	testCpuLimit := resource.MustParse("1000m")
	testMemRequest := resource.MustParse("1Gi")
	testCpuRequest := resource.MustParse("500m")

	cheProjectCloneContainer := &chev2.Container{
		Name:            "project-clone",
		Image:           "test-image",
		ImagePullPolicy: "IfNotPresent",
		Env: []corev1.EnvVar{
			{Name: "test-env-1", Value: "test-val-1"},
			{Name: "test-env-2", Value: "test-val-2"},
		},
		Resources: &chev2.ResourceRequirements{
			Limits: &chev2.ResourceList{
				Memory: &testMemLimit,
				Cpu:    &testCpuLimit,
			},
			Requests: &chev2.ResourceList{
				Memory: &testMemRequest,
				Cpu:    &testCpuRequest,
			},
		},
	}

	expectedProjectCloneConfig := &controllerv1alpha1.ProjectCloneConfig{
		Image:           "test-image",
		ImagePullPolicy: "IfNotPresent",
		Env: []corev1.EnvVar{
			{Name: "test-env-1", Value: "test-val-1"},
			{Name: "test-env-2", Value: "test-val-2"},
		},
		Resources: &corev1.ResourceRequirements{
			Limits: corev1.ResourceList{
				corev1.ResourceMemory: testMemLimit,
				corev1.ResourceCPU:    testCpuLimit,
			},
			Requests: corev1.ResourceList{
				corev1.ResourceMemory: testMemRequest,
				corev1.ResourceCPU:    testCpuRequest,
			},
		},
	}

	staleProjectCloneConfig := &controllerv1alpha1.ProjectCloneConfig{
		Image:           "other image",
		ImagePullPolicy: "Always",
		Env: []corev1.EnvVar{
			{Name: "other-env", Value: "other-val"},
		},
		Resources: &corev1.ResourceRequirements{
			Limits: corev1.ResourceList{
				corev1.ResourceMemory: resource.MustParse("1234Mi"),
				corev1.ResourceCPU:    resource.MustParse("1234m"),
			},
			Requests: corev1.ResourceList{
				corev1.ResourceMemory: resource.MustParse("1111Mi"),
				corev1.ResourceCPU:    resource.MustParse("1111m"),
			},
		},
	}

	type testCase struct {
		name                       string
		cheProjectCloneContainer   *chev2.Container
		existedObjects             []client.Object
		expectedProjectCloneConfig *controllerv1alpha1.ProjectCloneConfig
	}

	testCases := []testCase{
		{
			name:                       "Syncs Che project clone config to DevWorkspaceOperatorConfig",
			cheProjectCloneContainer:   cheProjectCloneContainer,
			expectedProjectCloneConfig: expectedProjectCloneConfig,
		},
		{
			name:                       "Updates existing DevWorkspaceOperatorConfig with new Che project clone config",
			cheProjectCloneContainer:   cheProjectCloneContainer,
			expectedProjectCloneConfig: expectedProjectCloneConfig,
			existedObjects: []client.Object{
				existingDWOC(&controllerv1alpha1.OperatorConfiguration{
					Workspace: &controllerv1alpha1.WorkspaceConfig{
						ProjectCloneConfig: staleProjectCloneConfig,
					},
				}),
			},
		},
		{
			name: "Removes fields from existing config when removed from CheCluster",
			cheProjectCloneContainer: &chev2.Container{
				Name:            "",
				Image:           "",
				ImagePullPolicy: "",
				Env:             nil,
				Resources:       nil,
			},
			expectedProjectCloneConfig: &controllerv1alpha1.ProjectCloneConfig{},
			existedObjects: []client.Object{
				existingDWOC(&controllerv1alpha1.OperatorConfiguration{
					Workspace: &controllerv1alpha1.WorkspaceConfig{
						ProjectCloneConfig: staleProjectCloneConfig,
					},
				}),
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			cheCluster := &chev2.CheCluster{
				ObjectMeta: v1.ObjectMeta{
					Name:      "eclipse-che",
					Namespace: "eclipse-che",
				},
				Spec: chev2.CheClusterSpec{DevEnvironments: chev2.CheClusterDevEnvironments{
					ProjectCloneContainer: testCase.cheProjectCloneContainer,
				}},
			}

			config := reconcileDWOC(t, cheCluster, nil, testCase.existedObjects...)

			diff := cmp.Diff(testCase.expectedProjectCloneConfig, config.Workspace.ProjectCloneConfig)
			assert.Empty(t, diff)
		})
	}
}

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
	"github.com/stretchr/testify/assert"
	appsv1 "k8s.io/api/apps/v1"
	v1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func TestReconcileDevWorkspaceConfigPodSchedulerName(t *testing.T) {
	type testCase struct {
		name                  string
		devEnvironments       chev2.CheClusterDevEnvironments
		existedObjects        []client.Object
		expectedSchedulerName string
	}

	testCases := []testCase{
		{
			name:                  "Create DevWorkspaceOperatorConfig with podSchedulerName",
			devEnvironments:       chev2.CheClusterDevEnvironments{PodSchedulerName: "test-scheduler"},
			expectedSchedulerName: "test-scheduler",
		},
		{
			name:                  "Update existing DevWorkspaceOperatorConfig when PodSchedulerName is added",
			devEnvironments:       chev2.CheClusterDevEnvironments{PodSchedulerName: "test-scheduler"},
			existedObjects:        []client.Object{existingDWOC(nil)},
			expectedSchedulerName: "test-scheduler",
		},
		{
			name:                  "Update existing DevWorkspaceOperatorConfig when PodSchedulerName is changed",
			devEnvironments:       chev2.CheClusterDevEnvironments{PodSchedulerName: "test-scheduler"},
			existedObjects:        []client.Object{existingDWOC(operatorConfigWithSchedulerName("previous-scheduler"))},
			expectedSchedulerName: "test-scheduler",
		},
		{
			name:                  "Update existing DevWorkspaceOperatorConfig when PodSchedulerName is removed",
			devEnvironments:       chev2.CheClusterDevEnvironments{PodSchedulerName: ""},
			existedObjects:        []client.Object{existingDWOC(operatorConfigWithSchedulerName("previous-scheduler"))},
			expectedSchedulerName: "",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			config := reconcileDWOC(t, &chev2.CheCluster{
				ObjectMeta: v1.ObjectMeta{
					Name:      "eclipse-che",
					Namespace: "eclipse-che",
				},
				Spec: chev2.CheClusterSpec{DevEnvironments: testCase.devEnvironments},
			}, nil, testCase.existedObjects...)

			assert.Equal(t, testCase.expectedSchedulerName, config.Workspace.SchedulerName)
		})
	}
}

func TestReconcileDevWorkspaceConfigRuntimeClassName(t *testing.T) {
	type testCase struct {
		name                     string
		devEnvironments          chev2.CheClusterDevEnvironments
		existedObjects           []client.Object
		expectedRuntimeClassName *string
	}

	testCases := []testCase{
		{
			name:                     "Create DevWorkspaceOperatorConfig with RuntimeClassName",
			devEnvironments:          chev2.CheClusterDevEnvironments{RuntimeClassName: new("test-runtime-class")},
			expectedRuntimeClassName: new("test-runtime-class"),
		},
		{
			name:                     "Update existing DevWorkspaceOperatorConfig when RuntimeClassName is added",
			devEnvironments:          chev2.CheClusterDevEnvironments{RuntimeClassName: new("test-runtime-class")},
			existedObjects:           []client.Object{existingDWOC(nil)},
			expectedRuntimeClassName: new("test-runtime-class"),
		},
		{
			name:                     "Update existing DevWorkspaceOperatorConfig when RuntimeClassName is changed",
			devEnvironments:          chev2.CheClusterDevEnvironments{RuntimeClassName: new("test-runtime-class")},
			existedObjects:           []client.Object{existingDWOC(operatorConfigWithRuntimeClassName("previous-runtime-class"))},
			expectedRuntimeClassName: new("test-runtime-class"),
		},
		{
			name:                     "Update existing DevWorkspaceOperatorConfig when RuntimeClassName is removed",
			devEnvironments:          chev2.CheClusterDevEnvironments{},
			existedObjects:           []client.Object{existingDWOC(operatorConfigWithRuntimeClassName("previous-runtime-class"))},
			expectedRuntimeClassName: nil,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			config := reconcileDWOC(t, &chev2.CheCluster{
				ObjectMeta: v1.ObjectMeta{
					Name:      "eclipse-che",
					Namespace: "eclipse-che",
				},
				Spec: chev2.CheClusterSpec{DevEnvironments: testCase.devEnvironments},
			}, nil, testCase.existedObjects...)

			assert.Equal(t, testCase.expectedRuntimeClassName, config.Workspace.RuntimeClassName)
		})
	}
}

func TestReconcileDevWorkspaceConfigDeploymentStrategy(t *testing.T) {
	type testCase struct {
		name                       string
		devEnvironments            chev2.CheClusterDevEnvironments
		existedObjects             []client.Object
		expectedDeploymentStrategy appsv1.DeploymentStrategyType
	}

	testCases := []testCase{
		{
			name:                       "Create DevWorkspaceOperatorConfig with DeploymentStrategy",
			devEnvironments:            chev2.CheClusterDevEnvironments{DeploymentStrategy: "Recreate"},
			expectedDeploymentStrategy: "Recreate",
		},
		{
			name:                       "Update existing DevWorkspaceOperatorConfig when DeploymentStrategy is added",
			devEnvironments:            chev2.CheClusterDevEnvironments{DeploymentStrategy: "Recreate"},
			existedObjects:             []client.Object{existingDWOC(nil)},
			expectedDeploymentStrategy: "Recreate",
		},
		{
			name:                       "Update existing DevWorkspaceOperatorConfig when DeploymentStrategy is changed",
			devEnvironments:            chev2.CheClusterDevEnvironments{DeploymentStrategy: "RollingUpdate"},
			existedObjects:             []client.Object{existingDWOC(operatorConfigWithDeploymentStrategy("Recreate"))},
			expectedDeploymentStrategy: "RollingUpdate",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			config := reconcileDWOC(t, &chev2.CheCluster{
				ObjectMeta: v1.ObjectMeta{
					Name:      "eclipse-che",
					Namespace: "eclipse-che",
				},
				Spec: chev2.CheClusterSpec{DevEnvironments: testCase.devEnvironments},
			}, nil, testCase.existedObjects...)

			assert.Equal(t, testCase.expectedDeploymentStrategy, config.Workspace.DeploymentStrategy)
		})
	}
}

func operatorConfigWithSchedulerName(schedulerName string) *controllerv1alpha1.OperatorConfiguration {
	return &controllerv1alpha1.OperatorConfiguration{
		Workspace: &controllerv1alpha1.WorkspaceConfig{
			SchedulerName: schedulerName,
		},
	}
}

func operatorConfigWithRuntimeClassName(runtimeClassName string) *controllerv1alpha1.OperatorConfiguration {
	return &controllerv1alpha1.OperatorConfiguration{
		Workspace: &controllerv1alpha1.WorkspaceConfig{
			RuntimeClassName: &runtimeClassName,
		},
	}
}

func operatorConfigWithDeploymentStrategy(deploymentStrategy string) *controllerv1alpha1.OperatorConfiguration {
	return &controllerv1alpha1.OperatorConfiguration{
		Workspace: &controllerv1alpha1.WorkspaceConfig{
			DeploymentStrategy: appsv1.DeploymentStrategyType(deploymentStrategy),
		},
	}
}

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

package pluginregistry

import (
	"maps"

	"github.com/eclipse-che/che-operator/pkg/common/chelabels"
	"github.com/eclipse-che/che-operator/pkg/common/chetypes"
	"github.com/eclipse-che/che-operator/pkg/common/constants"
	defaults "github.com/eclipse-che/che-operator/pkg/common/operator-defaults"
	"github.com/eclipse-che/che-operator/pkg/common/utils"
	"github.com/eclipse-che/che-operator/pkg/provision/resources"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
)

const (
	memoryLimit   = "256Mi"
	memoryRequest = "32Mi"
	cpuLimit      = "500m"
	cpuRequest    = "100m"

	embeddedOpenVSXRegistryMemoryLimit   = "4Gi"
	embeddedOpenVSXRegistryMemoryRequest = "512Mi"
)

func (r *PluginRegistryReconciler) buildDeployment(cheCtx *chetypes.CheContext) (*appsv1.Deployment, error) {
	image := defaults.GetPluginRegistryImage(cheCtx.CheCluster)
	imagePullPolicy := corev1.PullPolicy(utils.GetPullPolicyFromDockerImage(image))

	probePath := "/openvsx/api/version"

	selector := chelabels.GetLegacySelector(componentName)
	labels := chelabels.GetStandardLabels(componentName)
	maps.Copy(labels, selector)

	env, err := r.collectEnvVar(cheCtx)
	if err != nil {
		return nil, err
	}

	resourcesRequirements := r.collectResourceRequirements(cheCtx)

	deployment := &appsv1.Deployment{
		TypeMeta: metav1.TypeMeta{
			Kind:       "Deployment",
			APIVersion: "apps/v1",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:      componentName,
			Namespace: cheCtx.CheCluster.Namespace,
			Labels:    labels,
		},
		Spec: appsv1.DeploymentSpec{
			Selector: &metav1.LabelSelector{MatchLabels: selector},
			Strategy: appsv1.DeploymentStrategy{
				Type: appsv1.RollingUpdateDeploymentStrategyType,
				RollingUpdate: &appsv1.RollingUpdateDeployment{
					MaxSurge:       new(intstr.FromString("25%")),
					MaxUnavailable: new(intstr.FromString("25%")),
				},
			},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels: labels,
				},
				Spec: corev1.PodSpec{
					Containers: []corev1.Container{
						{
							Name:            componentName,
							Image:           image,
							ImagePullPolicy: imagePullPolicy,
							Ports: []corev1.ContainerPort{
								{
									Name:          "http",
									ContainerPort: 8080,
									Protocol:      "TCP",
								},
							},
							Env: env,
							EnvFrom: []corev1.EnvFromSource{
								{
									ConfigMapRef: &corev1.ConfigMapEnvSource{
										Optional: new(true),
										LocalObjectReference: corev1.LocalObjectReference{
											Name: componentName,
										},
									},
								},
							},
							Resources: resourcesRequirements,
							ReadinessProbe: &corev1.Probe{
								ProbeHandler: corev1.ProbeHandler{
									HTTPGet: &corev1.HTTPGetAction{
										Path: probePath,
										Port: intstr.IntOrString{
											Type:   intstr.Int,
											IntVal: int32(8080),
										},
										Scheme: corev1.URISchemeHTTP,
									},
								},
								InitialDelaySeconds: 3,
								FailureThreshold:    10,
								TimeoutSeconds:      3,
								SuccessThreshold:    1,
								PeriodSeconds:       10,
							},
							LivenessProbe: &corev1.Probe{
								ProbeHandler: corev1.ProbeHandler{
									HTTPGet: &corev1.HTTPGetAction{
										Path: probePath,
										Port: intstr.IntOrString{
											Type:   intstr.Int,
											IntVal: int32(8080),
										},
										Scheme: corev1.URISchemeHTTP,
									},
								},
								InitialDelaySeconds: 30,
								FailureThreshold:    10,
								TimeoutSeconds:      3,
								SuccessThreshold:    1,
								PeriodSeconds:       10,
							},
						},
					},
					RestartPolicy:                 corev1.RestartPolicyAlways,
					TerminationGracePeriodSeconds: new(int64(30)),
				},
			},
		},
	}

	if cheCtx.CheCluster.IsInternalPluginRegistryWithOpenVSXEnabled() {
		// Add time to start embedded VSX registry
		deployment.Spec.Template.Spec.Containers[0].LivenessProbe.InitialDelaySeconds = 300
		deployment.Spec.Template.Spec.Containers[0].LivenessProbe.FailureThreshold = 30
	}

	if err = resources.Deployment.Customize(
		cheCtx,
		deployment,
		cheCtx.CheCluster.Spec.Components.PluginRegistry.Deployment,
		constants.DefaultSecurityContextRunAsUser,
		constants.DefaultSecurityContextFsGroup,
	); err != nil {
		return nil, err
	}

	return deployment, nil
}

func (r *PluginRegistryReconciler) collectResourceRequirements(cheCtx *chetypes.CheContext) corev1.ResourceRequirements {
	resourceRequirements := corev1.ResourceRequirements{
		Requests: corev1.ResourceList{
			corev1.ResourceMemory: resource.MustParse(memoryRequest),
			corev1.ResourceCPU:    resource.MustParse(cpuRequest),
		},
		Limits: corev1.ResourceList{
			corev1.ResourceMemory: resource.MustParse(memoryLimit),
			corev1.ResourceCPU:    resource.MustParse(cpuLimit),
		},
	}

	if cheCtx.CheCluster.IsInternalPluginRegistryWithOpenVSXEnabled() {
		resourceRequirements.Requests[corev1.ResourceMemory] = resource.MustParse(embeddedOpenVSXRegistryMemoryRequest)
		resourceRequirements.Limits[corev1.ResourceMemory] = resource.MustParse(embeddedOpenVSXRegistryMemoryLimit)
	}

	return resourceRequirements
}

func (r *PluginRegistryReconciler) collectEnvVar(cheCtx *chetypes.CheContext) ([]corev1.EnvVar, error) {
	env := utils.GetGetArchitectureDependentEnvsByRegExp("^.*plugin_registry_image.*$")

	cm := &corev1.ConfigMap{}
	exists, err := resources.ConfigMap.Get(cheCtx, componentName, cheCtx.CheCluster.Namespace, cm)
	if err != nil {
		return nil, err
	}
	if exists {
		env = append(env,
			corev1.EnvVar{
				Name:  "CM_REVISION",
				Value: cm.GetResourceVersion(),
			},
		)
	}

	return env, nil
}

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

package monitoring

import (
	"github.com/eclipse-che/che-operator/pkg/common/chelabels"
	"github.com/eclipse-che/che-operator/pkg/common/chetypes"
	"github.com/eclipse-che/che-operator/pkg/common/constants"
	"github.com/eclipse-che/che-operator/pkg/common/infrastructure"
	monitoringv1 "github.com/prometheus-operator/prometheus-operator/pkg/apis/monitoring/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"
)

const (
	dwoServiceMonitorName        = "devworkspace"
	dwoPrometheusRoleName        = "devworkspace-prometheus"
	dwoPrometheusRoleBindingName = "devworkspace-prometheus"
)

type DWOMonitoringResourceProvider struct{}

func (r *DWOMonitoringResourceProvider) BuildPrometheusRoleBinding(_ *chetypes.CheContext) (*rbacv1.RoleBinding, error) {
	namespace, err := infrastructure.GetOperatorNamespace()
	if err != nil {
		return nil, err
	}

	roleBinding := &rbacv1.RoleBinding{
		TypeMeta: metav1.TypeMeta{
			Kind:       "RoleBinding",
			APIVersion: rbacv1.SchemeGroupVersion.String(),
		},
		ObjectMeta: metav1.ObjectMeta{
			Namespace: namespace,
			Name:      dwoPrometheusRoleBindingName,
			Labels:    chelabels.GetStandardLabels(componentName),
		},
		Subjects: []rbacv1.Subject{
			{
				Kind:      "ServiceAccount",
				Name:      getPrometheusServiceAccount(),
				Namespace: getOpenShiftMonitoringNamespace(),
			},
		},
		RoleRef: rbacv1.RoleRef{
			APIGroup: "rbac.authorization.k8s.io",
			Kind:     "Role",
			Name:     dwoPrometheusRoleName,
		},
	}

	return roleBinding, nil
}

func (r *DWOMonitoringResourceProvider) BuildPrometheusRole(_ *chetypes.CheContext) (*rbacv1.Role, error) {
	namespace, err := infrastructure.GetOperatorNamespace()
	if err != nil {
		return nil, err
	}

	role := &rbacv1.Role{
		TypeMeta: metav1.TypeMeta{
			Kind:       "Role",
			APIVersion: rbacv1.SchemeGroupVersion.String(),
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:      dwoPrometheusRoleName,
			Namespace: namespace,
			Labels:    chelabels.GetStandardLabels(componentName),
		},
		Rules: []rbacv1.PolicyRule{
			{
				APIGroups: []string{""},
				Resources: []string{"services", "endpoints", "pods"},
				Verbs:     []string{"get", "list", "watch"},
			},
		},
	}

	return role, nil
}

func (r *DWOMonitoringResourceProvider) BuildServiceMonitor(cheCtx *chetypes.CheContext) (*monitoringv1.ServiceMonitor, error) {
	operatorNamespace, err := infrastructure.GetOperatorNamespace()
	if err != nil {
		return nil, err
	}

	interval, err := getServiceMonitorInterval(cheCtx, dwoServiceMonitorName, cheCtx.CheCluster.Namespace)
	if err != nil {
		return nil, err
	}

	serviceMonitor := &monitoringv1.ServiceMonitor{
		TypeMeta: metav1.TypeMeta{
			Kind:       "ServiceMonitor",
			APIVersion: monitoringv1.SchemeGroupVersion.String(),
		},
		ObjectMeta: metav1.ObjectMeta{
			Namespace: cheCtx.CheCluster.Namespace,
			Name:      dwoServiceMonitorName,
			Labels:    chelabels.GetStandardLabels(componentName),
		},
		Spec: monitoringv1.ServiceMonitorSpec{
			Endpoints: []monitoringv1.Endpoint{
				{
					Interval:        interval,
					Scheme:          "https",
					Port:            metricsPortName,
					BearerTokenFile: "/var/run/secrets/kubernetes.io/serviceaccount/token",
					TLSConfig: &monitoringv1.TLSConfig{
						SafeTLSConfig: monitoringv1.SafeTLSConfig{
							InsecureSkipVerify: ptr.To(true),
						},
					},
				},
			},
			NamespaceSelector: monitoringv1.NamespaceSelector{
				MatchNames: []string{
					operatorNamespace,
				},
			},
			Selector: metav1.LabelSelector{
				MatchLabels: map[string]string{
					constants.KubernetesNameLabelKey: constants.DWOKubernetesNameLabelValue,
				},
			},
		},
	}

	return serviceMonitor, nil
}

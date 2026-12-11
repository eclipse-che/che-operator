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

package containercapabilities

import (
	"fmt"

	chev2 "github.com/eclipse-che/che-operator/api/v2"
	"github.com/eclipse-che/che-operator/pkg/common/chelabels"
	"github.com/eclipse-che/che-operator/pkg/provision/resources"
	"github.com/eclipse-che/che-operator/pkg/reconciler"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/eclipse-che/che-operator/pkg/common/chetypes"
	"github.com/eclipse-che/che-operator/pkg/common/constants"
	defaults "github.com/eclipse-che/che-operator/pkg/common/operator-defaults"
	securityv1 "github.com/openshift/api/security/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
)

const (
	DefaultContainerRunSccName   = "container-run"
	DefaultContainerBuildSccName = "container-build"
)

type ContainerCapability interface {
	GetUserRoleName() string
	GetUserClusterRoleBindingName() string
	getDWOClusterRoleName() string
	getDWOClusterRoleBindingName() string
	GetSCCName(cheCluster *chev2.CheCluster) string
	GetSCCNameOrDefault(cheCluster *chev2.CheCluster) string
	applySCCSpec(scc *securityv1.SecurityContextConstraints)
}

type CapabilitiesReconciler struct {
	reconciler.Reconcilable

	runCapability   *RunCapability
	buildCapability *BuildCapability
}

func NewReconciler() *CapabilitiesReconciler {
	return &CapabilitiesReconciler{
		runCapability:   NewRunCapability(),
		buildCapability: NewBuildCapability(),
	}
}

func (r *CapabilitiesReconciler) Reconcile(cheCtx *chetypes.CheContext) (reconcile.Result, bool, error) {
	// If container build/run capabilities are enabled, then container build/run configuration is supposed to be set as well
	// with default values, see `api/v2/checluster_webhook.go` and `api/v2/checluster_types.go` (for default values).
	if cheCtx.CheCluster.IsContainerBuildCapabilitiesEnabled() {
		if err := r.syncCapability(cheCtx, r.buildCapability); err != nil {
			return reconcile.Result{},
				false,
				fmt.Errorf("failed to reconcile Build capabilities: %w", err)
		}
	} else {
		if err := r.deleteCapability(cheCtx, r.buildCapability); err != nil {
			return reconcile.Result{}, false, err
		}
	}

	if cheCtx.CheCluster.IsContainerRunCapabilitiesEnabled() {
		if err := r.syncCapability(cheCtx, r.runCapability); err != nil {
			return reconcile.Result{},
				false,
				fmt.Errorf("failed to reconcile Run capabilities: %w", err)

		}
	} else {
		if err := r.deleteCapability(cheCtx, r.runCapability); err != nil {
			return reconcile.Result{}, false, err
		}
	}

	return reconcile.Result{}, true, nil
}

func (r *CapabilitiesReconciler) Finalize(cheCtx *chetypes.CheContext) error {
	return r.deleteAll(cheCtx)
}

func (r *CapabilitiesReconciler) syncCapability(cheCtx *chetypes.CheContext, cc ContainerCapability) error {
	// this check is needed to ensure that configuration is applied
	// after being updated by webhook. See `api/v2/checluster_webhook.go`
	sccName := cc.GetSCCName(cheCtx.CheCluster)
	if sccName == "" {
		return nil
	}

	if err := r.syncSCC(cheCtx, cc); err != nil {
		return err
	}

	if err := r.syncDWOClusterRole(cheCtx, cc); err != nil {
		return err
	}

	if err := r.syncDWOClusterRoleBinding(cheCtx, cc); err != nil {
		return err
	}

	if err := r.syncUserClusterRole(cheCtx, cc); err != nil {
		return err
	}

	return nil
}

func (r *CapabilitiesReconciler) syncSCC(cheCtx *chetypes.CheContext, cc ContainerCapability) error {
	scc := &securityv1.SecurityContextConstraints{}
	if exists, err := resources.Scc.Get(cheCtx, cc.GetSCCNameOrDefault(cheCtx.CheCluster), scc); exists {
		if chelabels.IsOperatorManaged(scc.Labels, defaults.GetCheFlavor()) {
			// SCC exists and is managed by the operator (custom SCC won't be updated).
			// Remove priority, see details https://issues.redhat.com/browse/CRW-389
			scc.Priority = nil
			// Merge desired spec fields into the cluster SCC to preserve k8s defaults
			// and avoid endless reconcile loop
			cc.applySCCSpec(scc)

			return resources.Scc.Sync(cheCtx, scc)
		}
	} else if err == nil {
		scc = &securityv1.SecurityContextConstraints{
			TypeMeta: metav1.TypeMeta{
				Kind:       "SecurityContextConstraints",
				APIVersion: securityv1.GroupVersion.String(),
			},
			ObjectMeta: metav1.ObjectMeta{
				Name:   cc.GetSCCNameOrDefault(cheCtx.CheCluster),
				Labels: chelabels.GetStandardLabels(defaults.GetCheFlavor()),
			},
		}
		cc.applySCCSpec(scc)

		// The SCC may exist but be invisible to the label-filtered cache (e.g. a custom SCC
		// without the `app.kubernetes.io/part-of=che.eclipse.org` label); never overwrite it.
		return client.IgnoreAlreadyExists(resources.Scc.Create(cheCtx, scc))
	} else {
		return err
	}

	return nil
}

func (r *CapabilitiesReconciler) syncUserClusterRole(cheCtx *chetypes.CheContext, cc ContainerCapability) error {
	clusterRole := &rbacv1.ClusterRole{
		TypeMeta: metav1.TypeMeta{
			Kind:       "ClusterRole",
			APIVersion: rbacv1.SchemeGroupVersion.String(),
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:   cc.GetUserRoleName(),
			Labels: chelabels.GetStandardLabels(defaults.GetCheFlavor()),
		},
		Rules: []rbacv1.PolicyRule{
			{
				APIGroups:     []string{"security.openshift.io"},
				Resources:     []string{"securitycontextconstraints"},
				Verbs:         []string{"use"},
				ResourceNames: []string{cc.GetSCCNameOrDefault(cheCtx.CheCluster)},
			},
		},
	}

	return resources.ClusterRole.Sync(cheCtx, clusterRole)
}

func (r *CapabilitiesReconciler) syncDWOClusterRoleBinding(cheCtx *chetypes.CheContext, cc ContainerCapability) error {
	clusterRoleBinding := &rbacv1.ClusterRoleBinding{
		TypeMeta: metav1.TypeMeta{
			Kind:       "ClusterRoleBinding",
			APIVersion: rbacv1.SchemeGroupVersion.String(),
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:   cc.getDWOClusterRoleBindingName(),
			Labels: chelabels.GetStandardLabels(defaults.GetCheFlavor()),
		},
		Subjects: []rbacv1.Subject{
			{
				Kind:      rbacv1.ServiceAccountKind,
				Name:      constants.DevWorkspaceServiceAccountName,
				Namespace: cheCtx.DWONamespace,
			},
		},
		RoleRef: rbacv1.RoleRef{
			Name:     cc.getDWOClusterRoleName(),
			APIGroup: "rbac.authorization.k8s.io",
			Kind:     "ClusterRole",
		},
	}
	return resources.ClusterRoleBinding.Sync(cheCtx, clusterRoleBinding)
}

func (r *CapabilitiesReconciler) syncDWOClusterRole(cheCtx *chetypes.CheContext, cc ContainerCapability) error {
	clusterRole := &rbacv1.ClusterRole{
		TypeMeta: metav1.TypeMeta{
			Kind:       "ClusterRole",
			APIVersion: rbacv1.SchemeGroupVersion.String(),
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:   cc.getDWOClusterRoleName(),
			Labels: chelabels.GetStandardLabels(defaults.GetCheFlavor()),
		},
		Rules: []rbacv1.PolicyRule{
			{
				APIGroups:     []string{"security.openshift.io"},
				Resources:     []string{"securitycontextconstraints"},
				Verbs:         []string{"get", "update", "use"},
				ResourceNames: []string{cc.GetSCCNameOrDefault(cheCtx.CheCluster)},
			},
		},
	}
	return resources.ClusterRole.Sync(cheCtx, clusterRole)
}

func (r *CapabilitiesReconciler) deleteAll(cheCtx *chetypes.CheContext) error {
	if err := r.deleteCapability(cheCtx, r.buildCapability); err != nil {
		return err
	}

	if err := r.deleteCapability(cheCtx, r.runCapability); err != nil {
		return err
	}

	return nil
}

func (r *CapabilitiesReconciler) deleteCapability(cheCtx *chetypes.CheContext, cc ContainerCapability) error {
	if err := resources.ClusterRoleBinding.Delete(cheCtx, cc.getDWOClusterRoleBindingName()); err != nil {
		return err
	}

	if err := resources.ClusterRole.Delete(cheCtx, cc.getDWOClusterRoleName()); err != nil {
		return err
	}

	if err := resources.ClusterRole.Delete(cheCtx, cc.GetUserRoleName()); err != nil {
		return err
	}

	sccName := cc.GetSCCNameOrDefault(cheCtx.CheCluster)
	scc := &securityv1.SecurityContextConstraints{}

	if exists, err := resources.Scc.Get(cheCtx, sccName, scc); err != nil {
		return err
	} else if exists && chelabels.IsOperatorManaged(scc.Labels, defaults.GetCheFlavor()) {
		return resources.Scc.Delete(cheCtx, sccName)
	}

	return nil
}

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

package workspacebasedomain

import (
	"errors"
	"fmt"

	"github.com/eclipse-che/che-operator/pkg/common/chetypes"
	"github.com/eclipse-che/che-operator/pkg/common/infrastructure"
	"github.com/eclipse-che/che-operator/pkg/common/utils"
	"github.com/eclipse-che/che-operator/pkg/provision/resources"
	"github.com/eclipse-che/che-operator/pkg/reconciler"
	configv1 "github.com/openshift/api/config/v1"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
)

type WorkspaceBaseDomainReconciler struct {
	reconciler.Reconcilable
}

func NewReconciler() *WorkspaceBaseDomainReconciler {
	return &WorkspaceBaseDomainReconciler{}
}

func (r *WorkspaceBaseDomainReconciler) Reconcile(cheCtx *chetypes.CheContext) (reconcile.Result, bool, error) {
	domain, err := r.resolveDomain(cheCtx)
	if err != nil {
		return reconcile.Result{},
			false,
			fmt.Errorf("failed to resolve workspace base domain: %w", err)
	}

	cheCtx.CheCluster.Status.WorkspaceBaseDomain = domain

	err = resources.CheCluster.SyncStatus(cheCtx)
	return reconcile.Result{}, err == nil, err
}

func (r *WorkspaceBaseDomainReconciler) Finalize(_ *chetypes.CheContext) error {
	return nil
}

func (r *WorkspaceBaseDomainReconciler) resolveDomain(cheCtx *chetypes.CheContext) (string, error) {
	domain := utils.ValueOrDef(
		cheCtx.CheCluster.Spec.Components.CheServer.ExtraProperties["CHE_INFRA_OPENSHIFT_ROUTE_HOST_DOMAIN__SUFFIX"],
		cheCtx.CheCluster.Spec.Networking.Domain, // must be set for Kubernetes, validated by the CheCluster webhook
	)

	// already configured
	if domain != "" {
		return domain, nil
	}

	if !infrastructure.IsOpenShift() {
		return "", errors.New("spec.networking.domain must be set on Kubernetes")
	}

	ingressConfig := &configv1.Ingress{}
	exists, err := resources.IngressConfig.Get(cheCtx, ingressConfig)
	if err != nil {
		return "", err
	}
	if !exists {
		return "", fmt.Errorf("failed to find Ingress %s (config.openshift.io/v1)", resources.IngressConfigResourceName)
	}

	// The OpenShift router generates default Route hosts from spec.appsDomain
	// when it is set, falling back to spec.domain otherwise.
	domain = utils.ValueOrDef(ingressConfig.Spec.AppsDomain, ingressConfig.Spec.Domain)
	if domain == "" {
		return "", fmt.Errorf(
			"both spec.appsDomain and spec.domain are empty in Ingress %s (config.openshift.io/v1)",
			resources.IngressConfigResourceName,
		)
	}

	return domain, nil
}

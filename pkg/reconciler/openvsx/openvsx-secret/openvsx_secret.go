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

package openvsxsecret

import (
	"fmt"

	"github.com/eclipse-che/che-operator/pkg/common/chelabels"
	"github.com/eclipse-che/che-operator/pkg/common/chetypes"
	"github.com/eclipse-che/che-operator/pkg/common/utils"
	"github.com/eclipse-che/che-operator/pkg/provision/resources"
	"github.com/eclipse-che/che-operator/pkg/reconciler"
	openvsxcommon "github.com/eclipse-che/che-operator/pkg/reconciler/openvsx/openvsx-common"
	openvsxdatabase "github.com/eclipse-che/che-operator/pkg/reconciler/openvsx/openvsx-database"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
)

type OpenVSXSecretReconciler struct {
	reconciler.Reconcilable
}

func NewReconciler() *OpenVSXSecretReconciler {
	return &OpenVSXSecretReconciler{}
}

func (r *OpenVSXSecretReconciler) Reconcile(cheCtx *chetypes.CheContext) (reconcile.Result, bool, error) {
	if cheCtx.CheCluster.IsInternalOpenVSXRegistryEnabled() {
		if err := r.syncAll(cheCtx); err != nil {
			return reconcile.Result{},
				false,
				fmt.Errorf("failed to reconcile OpenVSX secret: %w", err)
		}

		return reconcile.Result{}, true, nil
	}

	err := r.deleteAll(cheCtx)
	return reconcile.Result{}, err == nil, err
}

func (r *OpenVSXSecretReconciler) Finalize(_ *chetypes.CheContext) error {
	return nil
}

func (r *OpenVSXSecretReconciler) syncAll(cheCtx *chetypes.CheContext) error {
	secret := &corev1.Secret{
		TypeMeta: metav1.TypeMeta{
			Kind:       "Secret",
			APIVersion: "v1",
		},
		ObjectMeta: metav1.ObjectMeta{
			// Always generate under the default name: a custom CredentialsSecretName
			// means the user provides the Secret, and the operator must not create one there.
			Name:      openvsxcommon.DefaultCredentialsSecretName,
			Namespace: cheCtx.CheCluster.Namespace,
			Labels:    chelabels.GetStandardLabels(openvsxdatabase.ComponentName),
		},
		Type: corev1.SecretTypeOpaque,
		Data: map[string][]byte{
			"database-name":           []byte("openvsx"),
			"database-user":           []byte("openvsx"),
			"database-password":       []byte(utils.RandomString(16)),
			"openvsx-publisher-name":  []byte("openvsx-publisher"),
			"openvsx-publisher-token": []byte(utils.RandomString(32)),
			"openvsx-admin-name":      []byte("openvsx-admin"),
			"openvsx-admin-token":     []byte(utils.RandomString(32)),
		},
	}

	return client.IgnoreAlreadyExists(resources.Secret.Create(cheCtx, secret))
}

func (r *OpenVSXSecretReconciler) deleteAll(cheCtx *chetypes.CheContext) error {
	credentialsSecretName := openvsxcommon.GetCredentialsSecretName(cheCtx)

	secret := &corev1.Secret{}
	exists, err := resources.Secret.Get(cheCtx, credentialsSecretName, cheCtx.CheCluster.Namespace, secret)
	if err != nil {
		return err
	}

	// A credentials Secret provided by the user is not operator-managed and must be
	// preserved: the operator-generated default Secret is cleaned up only when the
	// referenced Secret is missing or was created by the operator itself.
	if !exists || chelabels.IsOperatorManaged(secret.Labels, openvsxdatabase.ComponentName) {
		return resources.Secret.Delete(cheCtx, openvsxcommon.DefaultCredentialsSecretName, cheCtx.CheCluster.Namespace)
	}

	return nil
}

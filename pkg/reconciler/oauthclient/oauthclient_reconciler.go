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

package oauthclient

import (
	"fmt"

	"github.com/eclipse-che/che-operator/pkg/common/chelabels"
	defaults "github.com/eclipse-che/che-operator/pkg/common/operator-defaults"
	"github.com/eclipse-che/che-operator/pkg/common/utils"
	"github.com/eclipse-che/che-operator/pkg/provision/resources"
	"github.com/eclipse-che/che-operator/pkg/reconciler"
	oauth "github.com/openshift/api/oauth/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	"github.com/eclipse-che/che-operator/pkg/common/chetypes"
)

type OAuthClientReconciler struct {
	reconciler.Reconcilable
}

func NewReconciler() *OAuthClientReconciler {
	return &OAuthClientReconciler{}
}

func (r *OAuthClientReconciler) Reconcile(cheCtx *chetypes.CheContext) (reconcile.Result, bool, error) {
	if err := r.syncAll(cheCtx); err != nil {
		return reconcile.Result{},
			false,
			fmt.Errorf("failed to reconcile OAuthClient: %w", err)
	}

	return reconcile.Result{}, true, nil
}

func (r *OAuthClientReconciler) Finalize(cheCtx *chetypes.CheContext) error {
	return r.deleteAll(cheCtx)
}

func (r *OAuthClientReconciler) deleteAll(cheCtx *chetypes.CheContext) error {
	return resources.OAuthClient.Delete(cheCtx, GetOAuthClientName(cheCtx))
}

func (r *OAuthClientReconciler) syncAll(cheCtx *chetypes.CheContext) error {
	name := GetOAuthClientName(cheCtx)

	oauthClient := &oauth.OAuthClient{
		TypeMeta: metav1.TypeMeta{
			Kind:       "OAuthClient",
			APIVersion: oauth.GroupVersion.String(),
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:   name,
			Labels: chelabels.GetStandardLabels(defaults.GetCheFlavor()),
		},
		RedirectURIs:                        []string{"https://" + cheCtx.CheHost + "/oauth/callback"},
		GrantMethod:                         oauth.GrantHandlerPrompt,
		AccessTokenInactivityTimeoutSeconds: cheCtx.CheCluster.Spec.Networking.Auth.OAuthAccessTokenInactivityTimeoutSeconds,
		AccessTokenMaxAgeSeconds:            cheCtx.CheCluster.Spec.Networking.Auth.OAuthAccessTokenMaxAgeSeconds,
	}

	actual := &oauth.OAuthClient{}
	exists, err := resources.OAuthClient.Get(cheCtx, name, actual)
	if err != nil {
		return err
	}

	if exists {
		oauthClient.Secret = utils.ValueOrDef(string(cheCtx.Authentication.ClientSecret), actual.Secret)
	} else {
		oauthClient.Secret = utils.ValueOrDef(string(cheCtx.Authentication.ClientSecret), utils.RandomString(16))
	}

	return resources.OAuthClient.Sync(cheCtx, oauthClient)
}

func GetOAuthClientName(cheCtx *chetypes.CheContext) string {
	return utils.ValueOrDef(
		cheCtx.CheCluster.Spec.Networking.Auth.OAuthClientName,
		cheCtx.CheCluster.Namespace+"-client",
	)
}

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

package server

import (
	"fmt"

	"github.com/eclipse-che/che-operator/pkg/common/chetypes"
	"github.com/eclipse-che/che-operator/pkg/common/constants"
	defaults "github.com/eclipse-che/che-operator/pkg/common/operator-defaults"
	"github.com/eclipse-che/che-operator/pkg/provision/resources"
	corev1 "k8s.io/api/core/v1"
)

func getComponentName() string {
	return defaults.GetCheFlavor()
}

func getOAuthConfigSecret(cheCtx *chetypes.CheContext, oauthProvider string) (*corev1.Secret, error) {
	secrets, err := resources.Secret.List(
		cheCtx,
		cheCtx.CheCluster.Namespace,
		map[string]string{
			constants.KubernetesPartOfLabelKey:    constants.CheEclipseOrg,
			constants.KubernetesComponentLabelKey: constants.OAuthScmConfiguration,
		},
		map[string]string{
			constants.CheEclipseOrgOAuthScmServer: oauthProvider,
		},
	)

	if err != nil {
		return nil, err
	} else if len(secrets) == 0 {
		return nil, nil
	} else if len(secrets) > 1 {
		return nil, fmt.Errorf("more than 1 OAuth %s configuration secrets found", oauthProvider)
	}

	return &secrets[0], nil
}

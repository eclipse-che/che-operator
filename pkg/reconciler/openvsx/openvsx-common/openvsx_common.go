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

package openvsxcommon

import (
	"github.com/eclipse-che/che-operator/pkg/common/chetypes"
	"k8s.io/utils/ptr"
)

// DefaultCredentialsSecretName is the name of the operator-generated credentials Secret.
// The operator always generates the Secret under this name. When CredentialsSecretName is set,
// workloads read the user-provided Secret instead and this one is left unused..
const DefaultCredentialsSecretName = "openvsx-credentials"

func GetCredentialsSecretName(cheCtx *chetypes.CheContext) string {
	return ptr.Deref(
		cheCtx.CheCluster.Spec.Components.OpenVSXRegistry.CredentialsSecretName,
		DefaultCredentialsSecretName,
	)
}

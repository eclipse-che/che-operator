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

package specmigration

import (
	"github.com/eclipse-che/che-operator/pkg/common/chetypes"
	"github.com/eclipse-che/che-operator/pkg/common/utils"
)

// addChownCapability appends the `CHOWN` capability.
// Reference issue: https://github.com/eclipse-che/che/issues/23748
func addChownCapability(cheCtx *chetypes.CheContext) error {
	runConfiguration := cheCtx.CheCluster.Spec.DevEnvironments.ContainerRunConfiguration
	if runConfiguration == nil ||
		runConfiguration.ContainerSecurityContext == nil ||
		runConfiguration.ContainerSecurityContext.Capabilities == nil {
		return nil
	}

	// Do nothing, it is overridden by a user.
	if len(runConfiguration.ContainerSecurityContext.Capabilities.Add) == 0 {
		return nil
	}

	runConfiguration.ContainerSecurityContext.Capabilities.Add = utils.AppendUnique(
		runConfiguration.ContainerSecurityContext.Capabilities.Add,
		"CHOWN",
	)
	return nil
}

// clearOpenVSXRegistryEnable drops a stored `false` from spec.components.openVSXRegistry.enable
// so that the CheCluster follows the operator default
// (`CHE_DEFAULT_SPEC_COMPONENTS_OPENVSX_REGISTRY_ENABLED`) instead of a value nobody chose.
func clearOpenVSXRegistryEnable(cheCtx *chetypes.CheContext) error {
	enable := cheCtx.CheCluster.Spec.Components.OpenVSXRegistry.Enable
	if enable == nil || *enable {
		return nil
	}

	cheCtx.CheCluster.Spec.Components.OpenVSXRegistry.Enable = nil
	return nil
}

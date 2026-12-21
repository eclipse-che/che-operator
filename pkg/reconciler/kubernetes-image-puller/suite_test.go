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

package kubernetesimagepuller

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/eclipse-che/che-operator/pkg/common/infrastructure"
	"github.com/eclipse-che/che-operator/pkg/common/test"
)

func TestKubernetesImagePuller(t *testing.T) {
	// Initialize operator defaults so that entry arguments computed during
	// spec tree construction (e.g. the default gateway image) can resolve them.
	// This does not replace the fake clusterapi clients; each spec still calls
	// test.StartOn to reset them.
	test.InitializeDefaults(infrastructure.OpenShiftV4)

	RegisterFailHandler(Fail)
	RunSpecs(t, "KubernetesImagePuller Reconciler Suite")
}

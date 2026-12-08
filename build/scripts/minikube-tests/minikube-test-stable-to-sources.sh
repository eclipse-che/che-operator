#!/bin/bash
#
# Copyright (c) 2019-2026 Red Hat, Inc.
# This program and the accompanying materials are made
# available under the terms of the Eclipse Public License 2.0
# which is available at https://www.eclipse.org/legal/epl-2.0/
#
# SPDX-License-Identifier: EPL-2.0
#
# Contributors:
#   Red Hat, Inc. - initial API and implementation
#

set -eo pipefail

export REPO_ROOT=$(cd "$(dirname "${BASH_SOURCE[0]}")/../../.." && pwd -P)
source "${REPO_ROOT}/build/scripts/minikube-tests/minikube-devworkspace-test-utils.sh"
source "${REPO_ROOT}/build/scripts/minikube-tests/minikube-logs-utils.sh"

# Set TMP_DIR before sourcing minikube-test.sh, so it reuses this directory
# and keeps this EXIT trap (with the log collection) instead of its own.
export TMP_DIR=$(mktemp -d)
trap 'rm -rf "$TMP_DIR"; catchFinish' EXIT

runTest() {
  . ${REPO_ROOT}/build/scripts/minikube-tests/minikube-test.sh \
      --install-from stable \
      --checluster-patch "${REPO_ROOT}/build/scripts/minikube-tests/minikube-checluster-patch.yaml"

  createDevWorkspace

  . ${REPO_ROOT}/build/scripts/minikube-tests/minikube-test.sh --update-to sources

  startAndWaitDevWorkspace
  stopAndWaitDevWorkspace
  deleteDevWorkspace
}

runTest

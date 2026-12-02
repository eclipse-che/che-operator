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

export NAMESPACE="eclipse-che"
export ARTIFACTS_DIR=${ARTIFACT_DIR:-"/tmp/artifacts-che"}
export KUBECTL_TIMEOUT="--request-timeout=30s"

catchFinish() {
  collectLogs
}

collectLogs() {
  mkdir -p "${ARTIFACTS_DIR}"

  local shellFlags=$-
  set +ex

  chectl server:logs -n "$NAMESPACE" -d "$ARTIFACTS_DIR"

  # restore the shell options that were in effect before muting them
  set -${shellFlags}
}

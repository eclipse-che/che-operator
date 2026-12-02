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

RESOURCES_DIR_NAME='resources'
NAMESPACED_DIR_NAME='namespaced'
CLUSTER_DIR_NAME='cluster'

catchFinish() {
  collectLogs
}

collectLogs() {
  mkdir -p "${ARTIFACTS_DIR}"

  # Run in a subshell with 'errexit' and 'xtrace' muted, so a failing kubectl
  # call does not abort the log collection, and the caller's shell options
  # are not modified.
  (
    set +ex
    collectClusterResources
  )
}

collectClusterResources() {
  local namespace
  local allNamespaces

  for namespace in $(kubectl get namespaces -o jsonpath="{.items[*].metadata.name}"); do
    collectNamespacedScopeResources "$namespace"
    collectNamespacedPodLogs "$namespace"
    collectNamespacedEvents "$namespace"
  done

  collectClusterScopeResources
}

collectNamespacedScopeResources() {
  local namespace="$1"
  if [[ -z "$namespace" ]]; then return; fi

  local STANDARD_KINDS=(
    "pods"
    "jobs"
    "deployments"
    "services"
    "ingresses"
    "configmaps"
    "secrets"
    "serviceaccounts"
    "roles"
    "rolebindings"
    "pvc"
  )

  local CRDS_KINDS
  CRDS_KINDS=($(kubectl get crds -o jsonpath="{.items[*].spec.names.plural}"))

  local KINDS=("${STANDARD_KINDS[@]}" "${CRDS_KINDS[@]}")

  local kind
  local dir
  local name
  local filename

  for kind in "${KINDS[@]}"; do
    dir="${ARTIFACTS_DIR}/${RESOURCES_DIR_NAME}/${NAMESPACED_DIR_NAME}/${namespace}/${kind}"
    mkdir -p "$dir"

    for name in $(kubectl get -n "$namespace" "$kind" -o jsonpath="{.items[*].metadata.name}"); do
      filename=${name//[:<>|*?]/_}
      kubectl get -n "$namespace" "$kind" "$name" -o yaml >"${dir}/${filename}.yaml"
    done
  done
}

collectNamespacedPodLogs() {
  local namespace="$1"
  if [[ -z "$namespace" ]]; then return; fi

  local dir
  local pod
  local container
  local filename

  dir="${ARTIFACTS_DIR}/${RESOURCES_DIR_NAME}/${NAMESPACED_DIR_NAME}/${namespace}/logs"
  mkdir -p "$dir"

  for pod in $(kubectl get -n "$namespace" pods -o jsonpath="{.items[*].metadata.name}"); do
    for container in $(kubectl get -n "$namespace" pod "$pod" -o jsonpath="{.spec.containers[*].name}"); do
      filename=${pod//[:<>|*?]/_}_${container//[:<>|*?]/_}
      kubectl logs -n "$namespace" "$pod" -c "$container" >"${dir}/${filename}.log"
    done
  done
}

collectNamespacedEvents() {
  local namespace="$1"
  if [[ -z "$namespace" ]]; then return; fi

  local dir
  dir="${ARTIFACTS_DIR}/${RESOURCES_DIR_NAME}/${NAMESPACED_DIR_NAME}/${namespace}"
  mkdir -p "$dir"

  kubectl get -n "$namespace" events >"${dir}/events.yaml"
}

collectClusterScopeResources() {
  local KINDS=(
    "crds"
    "pv"
    "clusterroles"
    "clusterrolebindings"
  )

  local kind
  local dir
  local name
  local filename

  for kind in "${KINDS[@]}"; do
    dir="${ARTIFACTS_DIR}/${RESOURCES_DIR_NAME}/${CLUSTER_DIR_NAME}/${kind}"
    mkdir -p "$dir"

    # Cluster-scoped resources must be queried without the '-n' option
    for name in $(kubectl get "$kind" -o jsonpath="{.items[*].metadata.name}"); do
      filename=${name//[:<>|*?]/_}
      kubectl get "$kind" "$name" -o yaml >"${dir}/${filename}.yaml"
    done
  done
}

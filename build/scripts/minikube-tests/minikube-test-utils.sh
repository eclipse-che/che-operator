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

export TEST_OPERATOR_IMAGE="test/che-operator:test"
export OPERATOR_NAMESPACE="eclipse-che"
export DEVWORKSPACE_OPERATOR_NAMESPACE="devworkspace-controller"

# The Makefile relies on .ONESHELL, which requires GNU make 3.82+.
# macOS ships GNU make 3.81; a newer one is installed by Homebrew as 'gmake'.
if [[ -n "${MAKE:-}" ]]; then
  MAKE_BIN="$MAKE"
elif command -v gmake &>/dev/null; then
  MAKE_BIN="gmake"
else
  MAKE_BIN="make"
fi

getCurrentPullRequestNumber() {
  local pr_number

  if [[ -n "${PULL_NUMBER:-}" ]]; then
    pr_number="$PULL_NUMBER"
  elif ! pr_number=$(gh pr view --json number --jq '.number' 2>/dev/null) || [[ -z "$pr_number" ]]; then
    echo "[ERROR] Failed to detect the pull request number with 'gh'" >&2
    return 1
  fi

  echo "$pr_number"
}

getPullRequestCommitHash() {
  local pr_number="$1"
  local sha

  if [[ -z "$pr_number" ]]; then
    echo "[ERROR] Pull request number is not set" >&2
    return 1
  fi

  if [[ -n "${PULL_PULL_SHA:-}" && "${PULL_NUMBER:-}" == "$pr_number" ]]; then
    sha="$PULL_PULL_SHA"
  elif ! sha=$(gh pr view "$pr_number" --json headRefOid --jq '.headRefOid' 2>/dev/null) || [[ -z "$sha" ]]; then
    echo "[ERROR] Failed to detect the head commit hash of pull request ${pr_number} with 'gh'" >&2
    return 1
  fi

  echo "$sha"
}

getPullRequestShortCommitHash() {
  local sha
  sha=$(getPullRequestCommitHash "$1") || return 1

  echo "${sha:0:6}"
}

clonePullRequestRepository() {
  local pr_number="$1"
  local sha
  local clone_path

  if [[ -z "$pr_number" ]]; then
    echo "[ERROR] Pull request number is not set" >&2
    return 1
  fi

  sha=$(getPullRequestCommitHash "$pr_number") || return 1

  clone_path=$(mktemp -d "${TMP_DIR}/che-operator-pr-${pr_number}-XXXXXX")
  # A shallow fetch of the PR head is much faster than a full clone.
  if ! git init --quiet "$clone_path" \
    || ! git -C "$clone_path" fetch --quiet --depth 1 https://github.com/eclipse-che/che-operator "pull/${pr_number}/head" \
    || [[ "$(git -C "$clone_path" rev-parse FETCH_HEAD)" != "$sha" ]]; then
    echo "[ERROR] Failed to clone pull request ${pr_number} at commit ${sha}" >&2
    return 1
  fi

  git -C "$clone_path" checkout --quiet --detach FETCH_HEAD

  echo "$clone_path"
}

getPullRequestOperatorImage() {
  local pr_number="$1"
  local short_sha
  local arch

  if [[ -z "$pr_number" ]]; then
    echo "[ERROR] Pull request number is not set" >&2
    return 1
  fi

  short_sha=$(getPullRequestShortCommitHash "$pr_number") || return 1
  arch=$(kubectl get nodes -o jsonpath='{.items[0].status.nodeInfo.architecture}')

  case "$arch" in
    amd64|arm64) ;;
    *)
      echo "[ERROR] Unsupported cluster architecture: '${arch}'" >&2
      return 1
      ;;
  esac

  local image="quay.io/eclipse/che-operator:pr-${pr_number}-${short_sha}-${arch}"

  # Fail fast if the image is not published yet, instead of hanging on the
  # image pull during the deploy. The image is built by the CI of the pull request.
  if ! docker manifest inspect "$image" &>/dev/null; then
    echo "[ERROR] Operator image '${image}' not found." >&2
    return 1
  fi

  echo "$image"
}


# Returns the DevWorkspace Operator ref to install for the given operator sources:
# the 'github.com/devfile/devworkspace-operator' version declared in go.mod.
# A released semver tag (e.g. 'v1.1.0') is returned as is (stable); any other
# version (a pre-release, pseudo-version etc.) maps to 'main' (next).
# Arguments:
#   $1 - the operator sources project with the go.mod to read
getDevWorkspaceOperatorVersion() {
  local source_project="$1"
  local version

  version=$(grep -E '^[[:space:]]+github\.com/devfile/devworkspace-operator ' "${source_project}/go.mod" | awk '{print $2}')
  if [[ -z "${version}" ]]; then
    echo "[ERROR] Failed to find the 'github.com/devfile/devworkspace-operator' dependency in ${source_project}/go.mod" >&2
    return 1
  fi

  if [[ "${version}" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
    echo "${version}"
  else
    echo "main"
  fi
}

# Generates chectl templates from the given operator sources and patches the operator image
# in them. Prints the path to the generated templates.
# Arguments:
#   $1 - the operator sources project to generate the templates from
#   $2 - the operator image to set in the templates
prepareTemplates() {
  local source_project="$1"
  local operator_image="$2"
  local templates_path
  local dwo_version

  templates_path=$(mktemp -d "${TMP_DIR}/templates-XXXXXX")

  dwo_version=$(getDevWorkspaceOperatorVersion "${source_project}") || return 1
  "${MAKE_BIN}" gen-chectl-tmpl SOURCE_PROJECT="${source_project}" TEMPLATES="${templates_path}" DWO_VERSION="${dwo_version}" >&2 || return 1
  yq -riSY '.spec.template.spec.containers[0].image = "'${operator_image}'"' "${templates_path}/che-operator/kubernetes/operator.yaml" >&2 || return 1
  yq -riSY '.spec.template.spec.containers[0].imagePullPolicy = "IfNotPresent"' "${templates_path}/che-operator/kubernetes/operator.yaml" >&2 || return 1

  echo "${templates_path}"
}

# Installs the DevWorkspace Operator at the version declared in the go.mod of the
# given operator sources by applying the Kubernetes resources of the matching
# devworkspace-operator tag ('main' for unreleased versions).
# Arguments:
#   $1 - the operator sources project with the go.mod to read
installDevWorkspaceOperator() {
  local source_project="$1"
  local dwo_version

  dwo_version=$(getDevWorkspaceOperatorVersion "${source_project}") || return 1
  echo "[INFO] Installing DevWorkspace Operator '${dwo_version}' declared in ${source_project}/go.mod"

  kubectl create namespace "${DEVWORKSPACE_OPERATOR_NAMESPACE}" --dry-run=client -o yaml | kubectl apply -f -
  kubectl apply -f "https://raw.githubusercontent.com/devfile/devworkspace-operator/${dwo_version}/deploy/deployment/kubernetes/combined.yaml"
  "${MAKE_BIN}" wait-devworkspace-running NAMESPACE="${DEVWORKSPACE_OPERATOR_NAMESPACE}"
}

# Downloads the chectl binary into "${TMP_DIR}/chectl-<channel>-<version>"
# and prints the path to the directory containing the chectl executable ('bin'),
# e.g. "${TMP_DIR}/chectl-stable-latest-XXXXXX/chectl/bin". Invoke chectl as "<dir>/run".
# Arguments:
#   $1 - channel: 'stable' or 'next'. Stable releases have semver tags, e.g. '7.125.0';
#       nightly 'next' releases have timestamped tags.
#   $2 - version: 'latest' or 'previous' release of the channel.
# Releases are taken from https://github.com/che-incubator/chectl.
downloadCheCtl() {
  local channel="$1"
  local version="$2"
  local platform
  local releases
  local tag
  local download_dir

  if [[ -z "$channel" ]]; then
    echo "[ERROR] chectl channel is not set" >&2
    return 1
  fi

  if [[ -z "$version" ]]; then
    echo "[ERROR] chectl version is not set" >&2
    return 1
  fi

  case "$(uname -s)/$(uname -m)" in
    Linux/x86_64) platform="linux-x64" ;;
    Linux/aarch64) platform="linux-arm64" ;;
    Darwin/arm64) platform="darwin-arm64" ;;
    Darwin/x86_64) platform="darwin-x64" ;;
    *)
      echo "[ERROR] Unsupported platform for chectl download: $(uname -s)/$(uname -m)" >&2
      return 1
      ;;
  esac

  if ! releases=$(gh release list --repo che-incubator/chectl --limit 100 --json tagName --jq '.[].tagName' 2>/dev/null); then
    echo "[ERROR] Failed to list chectl releases" >&2
    return 1
  fi

  # Stable releases have semver tags, e.g. '7.125.0'; nightly 'next' releases
  # have timestamped tags, e.g. '20260101000000'.
  case "$channel" in
    stable)
      tag=$(echo "$releases" | grep -E '^[0-9]+\.[0-9]+\.[0-9]+$' | sort -rV)
      ;;
    next)
      tag=$(echo "$releases" | grep -E '^[0-9]{10,}$' | sort -r)
      ;;
    *)
      echo "[ERROR] Unknown chectl channel: '${channel}'. Must be 'stable' or 'next'." >&2
      return 1
      ;;
  esac

  case "$version" in
    latest) tag=$(echo "$tag" | head -1) ;;
    previous) tag=$(echo "$tag" | sed -n 2p) ;;
    *)
      echo "[ERROR] Unknown chectl version: '${version}'. Must be 'latest' or 'previous'." >&2
      return 1
      ;;
  esac

  if [[ -z "$tag" ]]; then
    echo "[ERROR] Failed to detect the chectl ${version} ${channel} release" >&2
    return 1
  fi

  download_dir=$(mktemp -d "${TMP_DIR}/chectl-${channel}-${version}-XXXXXX")

  echo "[INFO] Downloading chectl ${tag} (${channel} ${version}, ${platform}) from che-incubator/chectl releases to ${download_dir}" >&2

  if ! curl -fsSL -o "${download_dir}/chectl.tar.gz" \
    "https://github.com/che-incubator/chectl/releases/download/${tag}/chectl-${platform}.tar.gz"; then
    echo "[ERROR] Failed to download chectl ${tag} for platform ${platform}" >&2
    return 1
  fi

  if ! tar -xzf "${download_dir}/chectl.tar.gz" -C "$download_dir"; then
    echo "[ERROR] Failed to unpack chectl ${tag}" >&2
    return 1
  fi
  rm -f "${download_dir}/chectl.tar.gz"

  local chectl_bin_dir
  chectl_bin_dir=$(dirname "$(find "$download_dir" -name chectl -type f | head -1)")
  if [[ ! -x "${chectl_bin_dir}/run" ]]; then
    echo "[ERROR] chectl executable not found in the chectl ${tag} archive" >&2
    return 1
  fi
  chmod +x "${chectl_bin_dir}/chectl" "${chectl_bin_dir}/run"

  echo "[INFO] chectl ${tag} downloaded to $(dirname ${chectl_bin_dir})" >&2

  echo "$chectl_bin_dir"
}

buildOperatorImageAndLoadToMinikube() {
  docker build -t "${TEST_OPERATOR_IMAGE}" -f "${REPO_ROOT}/Dockerfile" --build-arg SKIP_TESTS=true "${REPO_ROOT}"
  minikube image load "${TEST_OPERATOR_IMAGE}"
}

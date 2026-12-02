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

# A single entry point for installing or updating Eclipse Che on a minikube
# cluster for testing purpose.

set -eo pipefail

# When sourced by a wrapper script, reuse its TMP_DIR and EXIT trap, so the
# wrapper's cleanup (e.g. log collection) is not replaced by the one below.
if [[ -z "${TMP_DIR:-}" ]]; then
  export TMP_DIR=$(mktemp -d)
  trap 'rm -rf "$TMP_DIR"' EXIT
fi

export REPO_ROOT=$(cd "$(dirname "${BASH_SOURCE[0]}")/../../.." && pwd -P)
source "${REPO_ROOT}/build/scripts/minikube-tests/minikube-test-utils.sh"

# The Makefile relies on .ONESHELL, which requires GNU make 3.82+.
# macOS ships GNU make 3.81; a newer one is installed by Homebrew as 'gmake'.
if [[ -n "${MAKE:-}" ]]; then
  MAKE_BIN="$MAKE"
elif command -v gmake &>/dev/null; then
  MAKE_BIN="gmake"
else
  MAKE_BIN="make"
fi

export TEST_OPERATOR_IMAGE="test/che-operator:test"
export OPERATOR_NAMESPACE="eclipse-che"
export DEVWORKSPACE_OPERATOR_NAMESPACE="devworkspace-controller"

init() {
  FROM="none"
  unset FROM_OPTION
  unset FROM_PR_NUMBER

  TO="none"
  unset TO_OPTION
  unset TO_PR_NUMBER

  SKIP_DWO="false"
  unset CHECLUSTER_PATCH

  while [[ "$#" -gt 0 ]]; do
    case "$1" in
      --install-from)
        FROM_OPTION="$2"
        parseOptionValue "$1" FROM "$2"
        shift
        ;;
      --update-to)
        TO_OPTION="$2"
        parseOptionValue "$1" TO "$2"
        shift
        ;;
      --skip-dwo)
        SKIP_DWO="true"
        ;;
      --checluster-patch)
        if [[ -z "$2" || "$2" == -* ]]; then
          echo "[ERROR] Missing value for the '--checluster-patch' option."
          printUsage
          exit 1
        fi
        CHECLUSTER_PATCH="$2"
        shift
        ;;
      --help|-h)
        printUsage
        exit 0
        ;;
      *)
        echo "[ERROR] Unknown option: $1"
        printUsage
        exit 1
        ;;
    esac

    shift
  done

  if [[ "${FROM}" == "none" && "${TO}" == "none" ]]; then
    echo "[ERROR] At least one of '--install-from' or '--update-to' options is required"
    printUsage
    exit 1
  fi

  if [[ -n "${CHECLUSTER_PATCH}" && ! -f "${CHECLUSTER_PATCH}" ]]; then
    echo "[ERROR] The CheCluster CR patch file '${CHECLUSTER_PATCH}' does not exist"
    printUsage
    exit 1
  fi

  CHECTL_FLAGS=(--k8spodwaittimeout=6000000 --k8spodreadytimeout=6000000 --skip-devworkspace-operator --skip-cert-manager)
  if [[ -n "${CHECLUSTER_PATCH}" ]]; then
    CHECTL_FLAGS+=(--che-operator-cr-patch-yaml "${CHECLUSTER_PATCH}")
  fi
}

printUsage() {
  cat <<EOF
Usage: $(basename "$0") [OPTIONS]

A single entry point for installing or updating Eclipse Che on a minikube cluster for testing purpose.

Options:
  --install-from <target>  Install Eclipse Che from the given target:
                             pr              - the pull request of the current branch (PULL_NUMBER or 'gh')
                             pr=<number>     - the given pull request
                             pr=current      - same as 'pr'
                             next            - the latest 'next' channel version
                             stable          - the latest stable version
                             sources         - build from the local sources
                             none            - skip the install
  --update-to <target>     Update Eclipse Che to the given target. Same values as '--install-from'.
  --skip-dwo               Skip the DevWorkspace Operator installation.
  --checluster-patch <file>
                           Path to a CheCluster CR patch applied on top of the
                           default one during the deploy.
  --help, -h               Print this help.
EOF
}

# Parses the value of an option into the variables with the given prefix.
# Arguments:
#   $1 - option name, used in error messages, e.g. '--install-from'
#   $2 - variable prefix, e.g. 'FROM'
#   $3 - option value, e.g. 'pr', 'pr=2225', 'pr=current', 'next', 'sources'
# Sets:
#   <prefix>           - the target type: pr, next, stable, sources or none
#   <prefix>_PR_NUMBER - the pull request number, for the 'pr' target
parseOptionValue() {
  local option="$1"
  local prefix="$2"
  local value="$3"

  if [[ -z "${value}" || "${value}" == -* ]]; then
    echo "[ERROR] Missing value for the '${option}' option."
    printUsage
    exit 1
  fi

  local target="${value%%=*}"
  local argument=""
  if [[ "${value}" == *=* ]]; then
    argument="${value#*=}"
  fi

  case "${target}" in
    pr)
      # The pull request of the current branch is used by default.
      if [[ -z "${argument}" || "${argument}" == "current" ]]; then
        local pr_number
        if ! pr_number=$(getCurrentPullRequestNumber); then
          echo "[ERROR] Failed to detect the pull request of the current branch for '${option} ${value}'. Set the PULL_NUMBER environment variable."
          printUsage
          exit 1
        fi

        argument="${pr_number}"
      fi

      if [[ ! "${argument}" =~ ^[0-9]+$ ]]; then
        echo "[ERROR] Invalid '${option}' value: '${value}'. Expected 'pr', 'pr=<number>' or 'pr=current'."
        printUsage
        exit 1
      fi

      printf -v "${prefix}_PR_NUMBER" '%s' "${argument}"
      ;;
    sources)
      if [[ "${value}" == *=* ]]; then
        echo "[ERROR] Invalid '${option}' value: '${value}'. The 'sources' target does not accept an argument."
        printUsage
        exit 1
      fi
      ;;
    next|stable|none)
      if [[ "${value}" == *=* ]]; then
        echo "[ERROR] Invalid '${option}' value: '${value}'. The '${target}' target does not accept an argument."
        printUsage
        exit 1
      fi
      ;;
    *)
      echo "[ERROR] Unknown '${option}' value: '${value}'. Must be one of: pr, pr=<number>, pr=current, next, stable, sources, none"
      printUsage
      exit 1
      ;;
  esac

  printf -v "${prefix}" '%s' "${target}"
}

checkPrerequisites() {
  local tool
  local failed=false

  for tool in jq yq docker kubectl gh; do
    if ! command -v "$tool" &>/dev/null; then
      echo "[ERROR] '${tool}' is not installed"
      failed=true
    fi
  done

  if command -v yq &>/dev/null && ! yq --help 2>&1 | grep -q -- '--yaml-output'; then
    echo "[ERROR] The Python 'yq' (https://github.com/kislyuk/yq) is required: 'pip install yq' or 'brew install python-yq'"
    failed=true
  fi

  local make_version=$("$MAKE_BIN" --version 2>/dev/null | head -n 1 | awk '/GNU Make/ {print $3}')
  if [[ -z "$make_version" || "$(printf '%s\n' 3.82 "$make_version" | sort -V | head -n 1)" != "3.82" ]]; then
    echo "[ERROR] GNU make 3.82+ is required, found '${make_version:-unknown}': 'brew install make' or set MAKE"
    failed=true
  fi

  if [[ "$failed" == "true" ]]; then
    exit 1
  fi
}

installDevWorkspaceOperatorIfNotSkipped() {
  if [[ "${SKIP_DWO}" == "true" ]]; then
    echo "[INFO] Skipping the DevWorkspace Operator installation"
    return 0
  fi

  $MAKE_BIN install-certmgr

  installDevWorkspaceOperator "$1"
}

installFromNext() {
  local chectl_bin

  if [[ "${TO:-}" == "next" ]]; then
    chectl_bin=$(downloadCheCtl next previous)
  else
    chectl_bin=$(downloadCheCtl next latest)
  fi

  if [[ "${SKIP_DWO}" != "true" ]]; then
    $MAKE_BIN install-certmgr
    $MAKE_BIN install-devworkspace CHANNEL="next"
  fi

  "${chectl_bin}/run" server:deploy -p minikube "${CHECTL_FLAGS[@]}"
}

installFromStable() {
  local chectl_bin

  if [[ "${TO:-}" == "stable" ]]; then
    chectl_bin=$(downloadCheCtl stable previous)
  else
    chectl_bin=$(downloadCheCtl stable latest)
  fi

  if [[ "${SKIP_DWO}" != "true" ]]; then
    $MAKE_BIN install-certmgr
    $MAKE_BIN install-devworkspace CHANNEL="fast"
  fi

  "${chectl_bin}/run" server:deploy -p minikube "${CHECTL_FLAGS[@]}"
}

installFromPullRequest() {
  local operator_image
  local pr_clone_path
  local templates_path
  local chectl_bin

  operator_image=$(getPullRequestOperatorImage "$FROM_PR_NUMBER")
  pr_clone_path=$(clonePullRequestRepository "$FROM_PR_NUMBER")
  templates_path=$(prepareTemplates "${pr_clone_path}" "${operator_image}")

  if [[ "${SKIP_DWO}" != "true" ]]; then
    $MAKE_BIN install-certmgr
    installDevWorkspaceOperator "${pr_clone_path}"
  fi

  chectl_bin=$(downloadCheCtl next latest)
  "${chectl_bin}/run" server:deploy -p minikube "${CHECTL_FLAGS[@]}" --templates "${templates_path}"
}

installFromSources() {
  local templates_path
  local chectl_bin

  buildOperatorImageAndLoadToMinikube
  templates_path=$(prepareTemplates "${REPO_ROOT}" "${TEST_OPERATOR_IMAGE}")

  if [[ "${SKIP_DWO}" != "true" ]]; then
    $MAKE_BIN install-certmgr
    installDevWorkspaceOperator "${REPO_ROOT}"
  fi

  chectl_bin=$(downloadCheCtl next latest)
  "${chectl_bin}/run" server:deploy -p minikube "${CHECTL_FLAGS[@]}" --templates "${templates_path}"
}

upgradeToNext() {
  local chectl_bin

  chectl_bin=$(downloadCheCtl next latest)
  "${chectl_bin}/run" server:update -y

  "$MAKE_BIN" wait-eclipseche-reconciled NAMESPACE="$OPERATOR_NAMESPACE"
}

upgradeToStable() {
  local chectl_bin

  chectl_bin=$(downloadCheCtl stable latest)
  "${chectl_bin}/run" server:update -y

  "$MAKE_BIN" wait-eclipseche-reconciled NAMESPACE="$OPERATOR_NAMESPACE"
}

upgradeToPullRequest() {
  local operator_image
  local pr_clone_path
  local templates_path
  local chectl_bin

  operator_image=$(getPullRequestOperatorImage "$TO_PR_NUMBER")
  pr_clone_path=$(clonePullRequestRepository "$TO_PR_NUMBER")
  templates_path=$(prepareTemplates "${pr_clone_path}" "${operator_image}")

  chectl_bin=$(downloadCheCtl next latest)
  "${chectl_bin}/run" server:update -y --templates "${templates_path}"

  "$MAKE_BIN" wait-eclipseche-reconciled NAMESPACE="$OPERATOR_NAMESPACE"
}

upgradeToSources() {
  local templates_path
  local chectl_bin

  buildOperatorImageAndLoadToMinikube
  templates_path=$(prepareTemplates "${REPO_ROOT}" "${TEST_OPERATOR_IMAGE}")

  chectl_bin=$(downloadCheCtl next latest)
  "${chectl_bin}/run" server:update -y --templates "${templates_path}"

  "$MAKE_BIN" wait-eclipseche-reconciled NAMESPACE="$OPERATOR_NAMESPACE"
}

install() {
  case "${FROM}" in
    pr)
      installFromPullRequest
      ;;
    next)
      installFromNext
      ;;
    stable)
      installFromStable
      ;;
    sources)
      installFromSources
      ;;
    none)
      echo "[INFO] Skipping Eclipse Che install"
      ;;
    *)
      echo "[ERROR] Unknown '--install-from' value: '${FROM}'. Must be one of: pr, pr=<number>, pr=current, next, stable, sources, none"
      printUsage
      exit 1
      ;;
  esac
}

upgrade() {
  case "${TO}" in
    pr)
      upgradeToPullRequest
      ;;
    next)
      upgradeToNext
      ;;
    stable)
      upgradeToStable
      ;;
    sources)
      upgradeToSources
      ;;
    none)
      echo "[INFO] Skipping Eclipse Che upgrade"
      ;;
    *)
      echo "[ERROR] Unknown '--update-to' value: '${TO}'. Must be one of: pr, pr=<number>, pr=current, next, stable, sources, none"
      printUsage
      exit 1
      ;;
  esac
}

main() {
  install
  upgrade

  echo "[INFO] Completed"
}

pushd ${REPO_ROOT} >/dev/null

checkPrerequisites
init "$@"
main

popd >/dev/null

#!/usr/bin/env bash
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
source "${REPO_ROOT}/build/scripts/minikube-tests/minikube-test-utils.sh"
source "${REPO_ROOT}/build/scripts/minikube-tests/minikube-devworkspace-test-utils.sh"
source "${REPO_ROOT}/build/scripts/minikube-tests/minikube-logs-utils.sh"

export TMP_DIR=$(mktemp -d)

trap 'rm -rf "$TMP_DIR"; catchFinish' EXIT

# See chectl/src/tasks/installers/dex-installer.ts:
export DEX_CLIENT_ID="eclipse-che"
export DEX_CLIENT_SECRET="EclipseChe"
export IDENTITY_PROVIDER_URL="http://dex.dex:5556"
export TEST_OPERATOR_IMAGE="test/che-operator:test"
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

installDex() {
  echo "[INFO] Installing Dex"

  # The admin user's password hash is a '{{DEX_PASSWORD_HASH}}' placeholder in the Dex
  # ConfigMap template. Reuse a real bcrypt hash of an existing staticPasswords user
  # from the same template. The template cannot be parsed with yq since the
  # unrendered placeholders break the YAML syntax, hence the grep.
  DEX_PASSWORD_HASH=$(grep -o '\$2[aby]\$[^"[:space:]]*' "${CHECTL_ROOT}/resources/dex/configmap.yaml" | head -n1)
  if [[ -z "${DEX_PASSWORD_HASH}" ]]; then
    echo "[ERROR] No bcrypt password hash found in ${CHECTL_ROOT}/resources/dex/configmap.yaml" >&2
    return 1
  fi
  export DEX_PASSWORD_HASH

  local dex_dir="${TMP_DIR}/dex"
  cp -r "${CHECTL_ROOT}/resources/dex" "${dex_dir}"

  # Replace the chectl placeholders, see TemplatePlaceholders in chectl/src/tasks/installers/dex-installer.ts
  for file in configmap.yaml ingress.yaml; do
    # 'sed -i.bak' + 'rm' instead of 'sed -i' for GNU/BSD sed compatibility
    sed -i.bak -e "s|{{DOMAIN}}|${DOMAIN}|g" \
      -e "s|{{CLIENT_ID}}|${DEX_CLIENT_ID}|g" \
      -e "s|{{CLIENT_SECRET}}|${DEX_CLIENT_SECRET}|g" \
      -e "s|{{DEX_PASSWORD_HASH}}|${DEX_PASSWORD_HASH}|g" "${dex_dir}/${file}"
    rm -f "${dex_dir}/${file}.bak"
  done

  # Fail early if a chectl release renames the placeholders, instead of
  # applying templates with unrendered '{{...}}' values.
  for file in configmap.yaml ingress.yaml; do
    if grep -q '{{' "${dex_dir}/${file}"; then
      echo "[ERROR] Unrendered chectl placeholders remain in ${dex_dir}/${file}" >&2
      return 1
    fi
  done

  # chectl sets the Dex certificate DNS names programmatically,
  # see 'Create Certificates' task in chectl/src/tasks/installers/dex-installer.ts
  yq -riY ".spec.dnsNames = [\"dex.${DOMAIN}\", \"*.dex.${DOMAIN}\"]" "${dex_dir}/certificate.yaml"

  kubectl apply -f "${dex_dir}/namespace.yaml"
  kubectl wait --for=jsonpath='{.status.phase}'=Active namespace/dex --timeout=60s

  # Selfsigned CA first, then the Dex TLS certificate signed by it
  kubectl apply -f "${dex_dir}/selfsigned-issuer.yaml" -f "${dex_dir}/selfsigned-certificate.yaml"
  kubectl wait --for=condition=Ready certificate/dex-selfsigned -n dex --timeout=300s
  kubectl apply -f "${dex_dir}/issuer.yaml" -f "${dex_dir}/certificate.yaml"
  kubectl wait --for=condition=Ready certificate/dex -n dex --timeout=300s

  # Export the Dex CA certificate to configure the minikube API server later
  kubectl get secret dex.tls -n dex -o jsonpath='{.data.ca\.crt}' | base64 -d >"${TMP_DIR}/dex-ca.crt"

  kubectl apply -f "${dex_dir}/service-account.yaml" \
    -f "${dex_dir}/cluster-role.yaml" \
    -f "${dex_dir}/cluster-role-binding.yaml" \
    -f "${dex_dir}/service.yaml" \
    -f "${dex_dir}/ingress.yaml" \
    -f "${dex_dir}/configmap.yaml" \
    -f "${dex_dir}/deployment.yaml"

  kubectl wait --for=condition=Available deployment/dex -n dex --timeout=300s
}

configureMinikubeApiServer() {
  echo "[INFO] Configuring the minikube API server to trust Dex"

  # See 'Configure API server' task in chectl/src/tasks/platforms/minikube.ts
  minikube ssh "sudo mkdir -p /etc/ca-certificates"
  minikube cp "${TMP_DIR}/dex-ca.crt" /etc/ca-certificates/dex-ca.crt

  minikube start \
    --extra-config=apiserver.oidc-issuer-url="https://dex.${DOMAIN}" \
    --extra-config=apiserver.oidc-client-id="${DEX_CLIENT_ID}" \
    --extra-config=apiserver.oidc-ca-file=/etc/ca-certificates/dex-ca.crt \
    --extra-config=apiserver.oidc-username-claim=name \
    --extra-config=apiserver.oidc-username-prefix=- \
    --extra-config=apiserver.oidc-groups-claim=groups

  # The API server restarts asynchronously; retry the wait until the deadline,
  # since the first attempts may fail to connect before it is back up.
  local deadline=$((SECONDS + 600))
  until kubectl wait --for=condition=Ready pods -l component=kube-apiserver -n kube-system --timeout=30s; do
    if (( SECONDS >= deadline )); then
      echo "[ERROR] Timed out waiting for the kube-apiserver pod to become Ready" >&2
      return 1
    fi
    sleep 5
  done
}

prepareHelmCharts() {
  echo "[INFO] Preparing Helm charts"

  HELMCHART_DIR="${TMP_DIR}/helmcharts"
  cp -r "${REPO_ROOT}/helmcharts/next" "${HELMCHART_DIR}"

  # Set custom image
  OPERATOR_DEPLOYMENT="${HELMCHART_DIR}"/templates/che-operator.Deployment.yaml
  buildOperatorImageAndLoadToMinikube
  yq -riSY '.spec.template.spec.containers[0].image = "'${TEST_OPERATOR_IMAGE}'"' "${OPERATOR_DEPLOYMENT}"
  yq -riSY '.spec.template.spec.containers[0].imagePullPolicy = "Never"' "${OPERATOR_DEPLOYMENT}"
}

runTest() {
  local chectl_bin_dir
  chectl_bin_dir=$(downloadCheCtl next latest)
  # The chectl package bundles the Dex resources and the DevWorkspace Operator manifests
  CHECTL_ROOT=$(dirname "${chectl_bin_dir}")

  DOMAIN="$(minikube ip).nip.io"

  echo "[INFO] Installing cert-manager"
  ${MAKE_BIN} install-certmgr

  echo "[INFO] Installing DevWorkspace operator"
  installDevWorkspaceOperator "${REPO_ROOT}"

  installDex
  configureMinikubeApiServer
  prepareHelmCharts

  # Move the CheCluster CR template out of the chart before the install, so
  # 'helm install' does not render it with empty networking values. The CR is
  # applied below, patched with the test values.
  local checluster_template="templates/org_v2_checluster.yaml"
  mv "${HELMCHART_DIR}/${checluster_template}" "${TMP_DIR}/org_v2_checluster.yaml"

  helm install che "${HELMCHART_DIR}" \
    --create-namespace \
    --namespace "${NAMESPACE}"

  kubectl wait --for=condition=Available deployment/che-operator -n "${NAMESPACE}" --timeout=600s

  # Apply the test CheCluster CR patch on top of the chart template
  local checluster_patch="${REPO_ROOT}/build/scripts/minikube-tests/minikube-checluster-patch.yaml"
  yq -riY --slurpfile patch <(yq '.' "${checluster_patch}") '. * $patch[0]' "${TMP_DIR}/org_v2_checluster.yaml"

  yq -riY ".spec.networking.domain = \"${DOMAIN}\"" "${TMP_DIR}/org_v2_checluster.yaml"
  yq -riY ".spec.networking.auth.oAuthSecret = \"${DEX_CLIENT_SECRET}\"" "${TMP_DIR}/org_v2_checluster.yaml"
  yq -riY ".spec.networking.auth.oAuthClientName = \"${DEX_CLIENT_ID}\"" "${TMP_DIR}/org_v2_checluster.yaml"
  yq -riY ".spec.networking.auth.identityProviderURL = \"${IDENTITY_PROVIDER_URL}\"" "${TMP_DIR}/org_v2_checluster.yaml"

  kubectl apply -f "${TMP_DIR}/org_v2_checluster.yaml" -n "${NAMESPACE}"

  "${MAKE_BIN}" wait-eclipseche-reconciled NAMESPACE="${NAMESPACE}"

  createDevWorkspace
  startAndWaitDevWorkspace
  stopAndWaitDevWorkspace
  deleteDevWorkspace
}

runTest

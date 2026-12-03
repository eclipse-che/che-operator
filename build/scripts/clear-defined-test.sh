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

set -e

# Number of iterations to retry undefined/failed dependencies.
max_iterations="${CLEAR_DEFINED_ITERATIONS:-10}"

retry_modules=()
readarray -t modules < <(go list -m -mod=mod all)

# https://www.eclipse.org/legal/licenses/#approved
allowed_licenses=(
  "Adobe-Glyph"
  "Apache-1.0"
  "Apache-1.1"
  "Apache-2.0"
  "Artistic-2.0"
  "BlueOak-1.0.0"
  "BSL-1.0"
  "BSD-2-Clause"
  "BSD-2-Clause-FreeBSD"
  "BSD-2-Clause-Views"
  "BSD-3-Clause"
  "BSD-4-Clause"
  "0BSD"
  "CDDL-1.0"
  "CDDL-1.1"
  "CPL-1.0"
  "CC-BY-3.0"
  "CC-BY-4.0"
  "CC-BY-2.5"
  "CC-BY-SA-3.0"
  "CC-BY-SA-4.0"
  "CC0-1.0"
  "WTFPL"
  "EPL-1.0"
  "EPL-2.0"
  "EUPL-1.1"
  "EUPL-1.2"
  "FTL"
  "GFDL-1.3"
  "LGPL-2.1"
  "LGPL-2.1-or-later"
  "LGPL-3.0"
  "LGPL-3.0-or-later"
  "LGPL-2.0"
  "LGPL-2.0-or-later"
  "IPL-1.0"
  "ISC"
  "MIT"
  "MIT-0"
  "MPL-1.1"
  "MPL-2.0"
  "NTP"
  "OpenSSL"
  "PHP-3.01"
  "PostgreSQL"
  "OFL-1.1"
  "UNLICENSE"
  "Unicode-DFS-2015"
  "Unicode-DFS-2016"
  "Unicode-TOU"
  "UPL-1.0"
  "W3C"
  "W3C-20150513"
  "W3C-19980720"
  "X11"
  "Zlib"
  "ZPL-2.1"
)

# replaces to have a correct link for clearlydefined.io api request
declare -A replaced_modules=(
  # https://github.com/census-instrumentation/opencensus-go/commit/b1a01ee95db0e690d91d7193d037447816fae4c5
  ["go.opencensus.io v0.24.0"]="census-instrumentation/opencensus-go b1a01ee95db0e690d91d7193d037447816fae4c5"
  # https://github.com/go-git/go-git/commit/3eeb238da61eb9c7a324f3ee04f990ce89175642
  ["github.com/go-git/go-git/v5 v5.19.2"]="github.com/go-git/go-git 3eeb238da61eb9c7a324f3ee04f990ce89175642"
  # https://github.com/miekg/pkcs11/commit/b7c7893ab1a71197aabf7c9c9ff069644f1714c3
  ["github.com/miekg/pkcs11 v1.1.2"]="github.com/miekg/pkcs11 b7c7893ab1a71197aabf7c9c9ff069644f1714c3"
  # https://github.com/redis/go-redis/commit/0a836fb24c808795dfa561ddfdba613e6b4961ea
  ["github.com/redis/go-redis/extra/rediscmd/v9 v9.17.3"]="github.com/redis/go-redis/extra/rediscmd/v9 0a836fb24c808795dfa561ddfdba613e6b4961ea"
  ["github.com/redis/go-redis/extra/redisotel/v9 v9.17.3"]="github.com/redis/go-redis/extra/rediscmd/v9 0a836fb24c808795dfa561ddfdba613e6b4961ea"
  # https://github.com/open-telemetry/opentelemetry-go-contrib/commit/d8dabf67361a4619c353ad0637432f3d0d16ba63
  ["go.opentelemetry.io/contrib/exporters/autoexport v0.67.0"]="open-telemetry/opentelemetry-go-contrib d8dabf67361a4619c353ad0637432f3d0d16ba63"
  # https://github.com/open-telemetry/opentelemetry-go-contrib/commit/c8a87a60ba1b3374fd16df11fc3eeae6c41abbc9
  ["go.opentelemetry.io/contrib/bridges/prometheus v0.70.0"]="open-telemetry/opentelemetry-go-contrib c8a87a60ba1b3374fd16df11fc3eeae6c41abbc9"
  # https://github.com/open-telemetry/opentelemetry-go/commit/a3941ff595235e952774f0a581c7655bec93b0ab
  ["go.opentelemetry.io/otel/exporters/prometheus v0.64.0"]="open-telemetry/opentelemetry-go a3941ff595235e952774f0a581c7655bec93b0ab"
  # https://github.com/open-telemetry/opentelemetry-go/commit/66cfc9520e205b7d450183532772401bc2b6674c
  ["go.opentelemetry.io/otel v1.47.0"]="open-telemetry/opentelemetry-go 66cfc9520e205b7d450183532772401bc2b6674c"
  ["go.opentelemetry.io/otel/log v1.47.0"]="open-telemetry/opentelemetry-go 66cfc9520e205b7d450183532772401bc2b6674c"
  ["go.opentelemetry.io/otel/metric v1.47.0"]="open-telemetry/opentelemetry-go 66cfc9520e205b7d450183532772401bc2b6674c"
  ["go.opentelemetry.io/otel/sdk v1.47.0"]="open-telemetry/opentelemetry-go 66cfc9520e205b7d450183532772401bc2b6674c"
  ["go.opentelemetry.io/otel/trace v1.47.0"]="open-telemetry/opentelemetry-go 66cfc9520e205b7d450183532772401bc2b6674c"
  # https://github.com/open-telemetry/opentelemetry-go/commit/93a693edeed0e07ce5ebd1dfe67af42d1e2055d8
  ["go.opentelemetry.io/otel/metric/x v0.67.0"]="open-telemetry/opentelemetry-go 93a693edeed0e07ce5ebd1dfe67af42d1e2055d8"
  # https://github.com/GoogleCloudPlatform/opentelemetry-operations-go/commit/059f723244364dd67f86051b38d67c66094651bd
  ["github.com/GoogleCloudPlatform/opentelemetry-operations-go/detectors/gcp v1.33.0"]="github.com/GoogleCloudPlatform/opentelemetry-operations-go 059f723244364dd67f86051b38d67c66094651bd"
  # https://github.com/sirupsen/logrus/commit/6d6a132bc03324d4ceb78e1b927f995d014cda20
  ["github.com/sirupsen/logrus v1.10.2"]="github.com/sirupsen/logrus 6d6a132bc03324d4ceb78e1b927f995d014cda20"
  # https://github.com/grpc/grpc-go/commit/030ee8becb20ce4315d6bf2dfa26bdd876169dc4
  ["google.golang.org/grpc v1.83.2"]="grpc/grpc-go 030ee8becb20ce4315d6bf2dfa26bdd876169dc4"
  # https://github.com/docker/go-connections/commit/7997b0f0ac81b5b26ad7d3d2c02ca2e8fbc6c7d9
  ["github.com/docker/go-connections v0.7.0"]="github.com/docker/go-connections 7997b0f0ac81b5b26ad7d3d2c02ca2e8fbc6c7d9"
  # https://github.com/itchyny/timefmt-go/commit/304aadfb6e66a95a517f9a31011f4887ac138549
  ["github.com/itchyny/timefmt-go v0.1.8"]="github.com/itchyny/timefmt-go 304aadfb6e66a95a517f9a31011f4887ac138549"
  # https://github.com/onsi/gomega/commit/c933817422c6e533357f6e1171585e7a07d5aeba
  ["github.com/onsi/gomega v1.44.0"]="github.com/onsi/gomega c933817422c6e533357f6e1171585e7a07d5aeba"
  # https://github.com/vbatts/tar-split/commit/f42090b399874d8a529f38adbd798419997a92a3
  ["github.com/vbatts/tar-split v0.12.3"]="github.com/vbatts/tar-split f42090b399874d8a529f38adbd798419997a92a3"
  # https://github.com/etcd-io/bbolt/commit/e7a8b2dd498494a3766ba24dd94d3509e5588485
  ["go.etcd.io/bbolt v1.5.0"]="etcd-io/bbolt e7a8b2dd498494a3766ba24dd94d3509e5588485"
  # https://github.com/googleapis/go-genproto/commit/da73d73af1c5183531788b6e26a2d1ce2c9faab7
  ["google.golang.org/genproto/googleapis/api v0.0.0-20260825221802-da73d73af1c5"]="googleapis/go-genproto da73d73af1c5183531788b6e26a2d1ce2c9faab7"
  ["google.golang.org/genproto/googleapis/rpc v0.0.0-20260825221802-da73d73af1c5"]="googleapis/go-genproto da73d73af1c5183531788b6e26a2d1ce2c9faab7"
)

# replaces to have a correct link for clearlydefined.io api request
declare -A replaced_paths=(
  ["github.com/go-git/go-git"]="go-git/go-git"
  ["github.com/miekg/pkcs11"]="miekg/pkcs11"
  ["github.com/docker/go-connections"]="docker/go-connections"
  ["github.com/itchyny/timefmt-go"]="itchyny/timefmt-go"
  ["github.com/onsi/gomega"]="onsi/gomega"
  ["github.com/vbatts/tar-split"]="vbatts/tar-split"
  ["github.com/redis/go-redis/extra/rediscmd/v9"]="redis/go-redis"
  ["github.com/redis/go-redis/extra/redisotel/v9"]="redis/go-redis"
  ["github.com/GoogleCloudPlatform/opentelemetry-operations-go"]="googlecloudplatform/opentelemetry-operations-go"
  ["github.com/sirupsen/logrus"]="sirupsen/logrus"
)

# replaces to have a correct link for clearlydefined.io api request
declare -A replaced_api_suffix=(
  ["go-git/go-git"]="git/github"
  ["miekg/pkcs11"]="git/github"
  ["docker/go-connections"]="git/github"
  ["itchyny/timefmt-go"]="git/github"
  ["onsi/gomega"]="git/github"
  ["vbatts/tar-split"]="git/github"
  ["etcd-io/bbolt"]="git/github"
  ["googleapis/go-genproto"]="git/github"
  ["redis/go-redis"]="git/github"
  ["redis/go-redis"]="git/github"
  ["open-telemetry/opentelemetry-go-contrib"]="git/github"
  ["open-telemetry/opentelemetry-go"]="git/github"
  ["census-instrumentation/opencensus-go"]="git/github"
  ["googlecloudplatform/opentelemetry-operations-go"]="git/github"
  ["sirupsen/logrus"]="git/github"
  ["golang/tools"]="git/github"
  ["grpc/grpc-go"]="git/github"
  ["kubernetes/api"]="git/github"
  ["kubernetes/apimachinery"]="git/github"
  ["kubernetes/apiserver"]="git/github"
  ["kubernetes/client-go"]="git/github"
  ["kubernetes/utils"]="git/github"
)

# Exceptions for dependencies that are not yet harvested in clearlydefined.io
# License must be checked manually
# https://clearlydefined.io/harvest
declare -A ignored_paths=(
  ["github.com/che-incubator/kubernetes-image-puller-operator"]="Harvesting is in progress"
  ["github.com/containers/ocicrypt"]="Harvesting is in progress"
  ["github.com/coreos/go-oidc"]="Harvesting is in progress"
  ["github.com/devfile/api/v2"]="Harvesting is in progress"
  ["github.com/devfile/devworkspace-operator"]="Harvesting is in progress"
  ["github.com/docker/docker-credential-helpers"]="Harvesting is in progress"
  ["github.com/fxamacker/cbor/v2"]="Harvesting is in progress"
  ["github.com/go-openapi/swag"]="Harvesting is in progress"
  ["github.com/go-openapi/swag/cmdutils"]="Harvesting is in progress"
  ["github.com/go-openapi/swag/fileutils"]="Harvesting is in progress"
  ["github.com/go-openapi/swag/loading"]="Harvesting is in progress"
  ["github.com/go-openapi/swag/mangling"]="Harvesting is in progress"
  ["github.com/go-openapi/swag/netutils"]="Harvesting is in progress"
  ["github.com/go-openapi/swag/stringutils"]="Harvesting is in progress"
  ["github.com/go-openapi/testify/enable/yaml/v2"]="Harvesting is in progress"
  ["github.com/go-openapi/testify/v2"]="Harvesting is in progress"
  ["github.com/google/cel-go"]="Harvesting is in progress"
  ["github.com/google/go-containerregistry"]="Harvesting is in progress"
  ["github.com/grpc-ecosystem/grpc-health-probe"]="Harvesting is in progress"
  ["github.com/itchyny/gojq"]="Harvesting is in progress"
  ["github.com/joelanford/ignore"]="Harvesting is in progress"
  ["github.com/mattn/go-sqlite3"]="Harvesting is in progress"
  ["github.com/onsi/ginkgo/v2"]="Harvesting is in progress"
  ["github.com/openshift/api"]="Harvesting is in progress"
  ["github.com/openshift/client-go"]="Harvesting is in progress"
  ["github.com/openshift/controller-runtime-common"]="Harvesting is in progress"
  ["github.com/openshift/library-go"]="Harvesting is in progress"
  ["github.com/openshift/osincli"]="Harvesting is in progress"
  ["github.com/operator-framework/api"]="Harvesting is in progress"
  ["github.com/operator-framework/operator-lifecycle-manager"]="Harvesting is in progress"
  ["github.com/operator-framework/operator-registry"]="Harvesting is in progress"
  ["go.etcd.io/etcd/api/v3"]="Harvesting is in progress"
  ["go.etcd.io/etcd/pkg/v3"]="Harvesting is in progress"
  ["go.etcd.io/etcd/server/v3"]="Harvesting is in progress"
  ["go.etcd.io/raft/v3"]="Harvesting is in progress"
  ["go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"]="Harvesting is in progress"
  ["go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"]="Harvesting is in progress"
  ["go.podman.io/common"]="Harvesting is in progress"
  ["go.podman.io/image/v5"]="Harvesting is in progress"
  ["go.podman.io/storage"]="Harvesting is in progress"
  ["k8s.io/api"]="Harvesting is in progress"
  ["k8s.io/apiextensions-apiserver"]="Harvesting is in progress"
  ["k8s.io/apimachinery"]="Harvesting is in progress"
  ["k8s.io/apiserver"]="Harvesting is in progress"
  ["k8s.io/client-go"]="Harvesting is in progress"
  ["k8s.io/code-generator"]="Harvesting is in progress"
  ["k8s.io/component-base"]="Harvesting is in progress"
  ["k8s.io/gengo/v2"]="Harvesting is in progress"
  ["k8s.io/kms"]="Harvesting is in progress"
  ["k8s.io/kube-aggregator"]="Harvesting is in progress"
  ["k8s.io/streaming"]="Harvesting is in progress"
  ["k8s.io/utils"]="Harvesting is in progress"
  ["sigs.k8s.io/apiserver-network-proxy/konnectivity-client"]="Harvesting is in progress"
  ["sigs.k8s.io/controller-runtime"]="Harvesting is in progress"
  ["sigs.k8s.io/controller-tools"]="Harvesting is in progress"
  ["sigs.k8s.io/kind"]="Harvesting is in progress"
)

declare -A ignored_paths_licenses=(
  ["github.com/che-incubator/kubernetes-image-puller-operator"]="EPL-2.0"
  ["github.com/containers/ocicrypt"]="Apache-2.0"
  ["github.com/coreos/go-oidc"]="Apache-2.0"
  ["github.com/devfile/api/v2"]="Apache-2.0"
  ["github.com/devfile/devworkspace-operator"]="Apache-2.0"
  ["github.com/docker/docker-credential-helpers"]="MIT"
  ["github.com/fxamacker/cbor/v2"]="MIT"
  ["github.com/go-openapi/swag"]="Apache-2.0"
  ["github.com/go-openapi/swag/cmdutils"]="Apache-2.0"
  ["github.com/go-openapi/swag/fileutils"]="Apache-2.0"
  ["github.com/go-openapi/swag/loading"]="Apache-2.0"
  ["github.com/go-openapi/swag/mangling"]="Apache-2.0"
  ["github.com/go-openapi/swag/netutils"]="Apache-2.0"
  ["github.com/go-openapi/swag/stringutils"]="Apache-2.0"
  ["github.com/go-openapi/testify/enable/yaml/v2"]="Apache-2.0"
  ["github.com/go-openapi/testify/v2"]="Apache-2.0"
  ["github.com/google/cel-go"]="Apache-2.0"
  ["github.com/google/go-containerregistry"]="Apache-2.0"
  ["github.com/grpc-ecosystem/grpc-health-probe"]="Apache-2.0"
  ["github.com/itchyny/gojq"]="MIT"
  ["github.com/joelanford/ignore"]="Apache-2.0"
  ["github.com/mattn/go-sqlite3"]="MIT"
  ["github.com/onsi/ginkgo/v2"]="MIT"
  ["github.com/openshift/api"]="Apache-2.0"
  ["github.com/openshift/client-go"]="Apache-2.0"
  ["github.com/openshift/controller-runtime-common"]="Apache-2.0"
  ["github.com/openshift/library-go"]="Apache-2.0"
  ["github.com/openshift/osincli"]="BSD-3-Clause"
  ["github.com/operator-framework/api"]="Apache-2.0"
  ["github.com/operator-framework/operator-lifecycle-manager"]="Apache-2.0"
  ["github.com/operator-framework/operator-registry"]="Apache-2.0"
  ["go.etcd.io/etcd/api/v3"]="Apache-2.0"
  ["go.etcd.io/etcd/pkg/v3"]="Apache-2.0"
  ["go.etcd.io/etcd/server/v3"]="Apache-2.0"
  ["go.etcd.io/raft/v3"]="Apache-2.0"
  ["go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"]="Apache-2.0"
  ["go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"]="Apache-2.0"
  ["go.podman.io/common"]="Apache-2.0"
  ["go.podman.io/image/v5"]="Apache-2.0"
  ["go.podman.io/storage"]="Apache-2.0"
  ["k8s.io/api"]="Apache-2.0"
  ["k8s.io/apiextensions-apiserver"]="Apache-2.0"
  ["k8s.io/apimachinery"]="Apache-2.0"
  ["k8s.io/apiserver"]="Apache-2.0"
  ["k8s.io/client-go"]="Apache-2.0"
  ["k8s.io/code-generator"]="Apache-2.0"
  ["k8s.io/component-base"]="Apache-2.0"
  ["k8s.io/gengo/v2"]="Apache-2.0"
  ["k8s.io/kms"]="Apache-2.0"
  ["k8s.io/kube-aggregator"]="Apache-2.0"
  ["k8s.io/streaming"]="Apache-2.0"
  ["k8s.io/utils"]="Apache-2.0"
  ["sigs.k8s.io/apiserver-network-proxy/konnectivity-client"]="Apache-2.0"
  ["sigs.k8s.io/controller-runtime"]="Apache-2.0"
  ["sigs.k8s.io/controller-tools"]="Apache-2.0"
  ["sigs.k8s.io/kind"]="Apache-2.0"
)

declare -A declared_licenses=(
  # https://github.com/microsoft/hcsshim?tab=MIT-1-ov-file#readme
  ["github.com/Microsoft/hcsshim"]="MIT"
  # https://github.com/fatih/color?tab=MIT-1-ov-file#readme
  ["github.com/fatih/color"]="MIT"
)

ERRORS_FILE=$(mktemp)
trap 'rm -f "$ERRORS_FILE"' EXIT

retryUrl() {
  local url="$1"
  local max_retries="${2:-5}" # Default: 5 attempts
  local sleep_time=1          # Delay between retries in seconds

  local response status body

  for ((i = 1; i <= max_retries; i++)); do
    # Append HTTP code on a new line at the end of the output
    response=$(curl -s --max-time 5 -w "\n%{http_code}" "$url")

    # Extract status code from the last line
    status=$(tail -n1 <<< "$response")

    # Extract response body (all lines except the last one)
    body=$(sed '$d' <<< "$response")

    # Break ONLY on 200 OK (404 will fall through and trigger a retry)
    if [[ "$status" == "200" || "$status" == "404" ]]; then
      break
    fi

    body="TIMEOUT"

    # Wait before retrying (skip delay on the final attempt)
    (( i < max_retries )) && sleep "$sleep_time"

    timeout=$((timeout * 2))
  done

  printf '%s' "$body"
}

# Records a failed module so it can be retried in the next iteration.
# On the last iteration the formatted error line is also written to the
# errors file so it is reported and causes a non-zero exit.
recordError() {
  local result="$1"
  local module="$2"
  local license="$3"
  local score="$4"
  local url="$5"

  retry_modules+=("$module")

  if (( i == max_iterations )); then
    printf "%-7s %-70s %-25s %-10s %s\n" "$result" "$module" "$license" "$score" "$url" >> "$ERRORS_FILE"
  fi
}

for ((i = 1; i <= max_iterations; i++)); do
  echo "[INFO] >>>>>>>>>>>>>>>>>>>>>>> Iteration $i <<<<<<<<<<<<<<<<<<<<<<<"

  for module in "${modules[@]}"; do
      # ignore the first dependency which is the current module
      if [[ "$module" == "github.com/eclipse-che/che-operator" ]]; then
          continue
      fi

     if [[ "$module" == golang.org* ]]; then
          continue
      fi

      # respect the replace directive in go.mod file
      if [[ "${module}" == *"=>"* ]]; then
          module="${module#*=> }"
      fi

      orig_module="$module"
      if [[ -v replaced_modules["$orig_module"] ]]; then
        module=${replaced_modules[$orig_module]}
      fi

      path=$(echo "$module" | awk '{print $1}')

      if [[ -v ignored_paths["$path"] ]]; then
        license="${ignored_paths_licenses["$path"]}"
        reason="${ignored_paths["$path"]}"

        printf "%-7s %-70s %-25s %-10s %s\n" "[WARN]" "$orig_module" "$license" "N/A" "$reason"

        continue
      fi

      path=$(echo "$module" | awk '{print $1}')
      if [[ -v replaced_paths["$path"] ]]; then
        path=${replaced_paths[$path]}
      fi

      version=$(echo "$module" | awk '{print $2}')

      api_suffix="go/golang"
      if [[ -v replaced_api_suffix["$path"] ]]; then
        api_suffix=${replaced_api_suffix[$path]}
      fi

      orig_url="https://api.clearlydefined.io/definitions/${api_suffix}/${path}/${version}"
      url=$orig_url

      score=""
      body=$(retryUrl "$url")
      if [[ $body == "TIMEOUT" ]]; then
        recordError "[TIMEOUT]" "$orig_module" "N/A" "N/A" "$url"
        continue
      elif [[ ! -z "$body" ]]; then
        set -e
        if ! score=$(echo "$body" | jq -e -r '.scores.effective' 2>/dev/null); then
          score=""
        fi
        set +e
      fi

      # try a shorter path if the first one returns null
      while [[ "$score" == "" ]] || [[ "$score" == "null" ]] || [[ "$score" == "35" ]]; do
          # remove the last part of the path
          path="${path%/*}"
          old_url=$url
          url="https://api.clearlydefined.io/definitions/go/golang/${path}/${version}"

          # if the path is the same as the old one, break to avoid infinite loop
          if [[ "$url" == "$old_url" ]]; then
              score="N/A"
              break
          fi

          # get the score again
          score=""
          body=$(retryUrl "$url")
          if [[ $body == "TIMEOUT" ]]; then
            recordError "[TIMEOUT]" "$orig_module" "N/A" "N/A" "$url"
            continue
          elif [[ ! -z "$body" ]]; then
            set -e
            if ! score=$(echo "$body" | jq -e -r '.scores.effective' 2>/dev/null); then
              score=""
            fi
            set +e
          fi
      done

      if [[ $score == "N/A" || $score == "" ]]; then
        recordError "[ERROR]" "$orig_module" "N/A" "N/A" "$orig_url"
        continue
      fi

      if [[ -v declared_licenses["$path"] ]]; then
        license="${declared_licenses["$path"]}"
        license_approved=true
      else
        # analyze the license
        license=$(curl -s "$url" | jq -r '.licensed.declared')
        license="${license%% AND*}"

        # Handle OR licenses - split and check each one
        IFS=' OR ' read -ra license_parts <<< "$license"
        license_approved=false
        for license_part in "${license_parts[@]}"; do
          for allowed_license in "${allowed_licenses[@]}"; do
            if [[ "${allowed_license^^}" == "${license_part^^}" ]]; then
              license_approved=true
              break 2
            fi
          done
        done
      fi

      if [[ $license_approved == "false" ]]; then
        recordError "[ERROR]" "$orig_module" "$license" "$score" "$url"
        continue
      fi

      # analyze the score
      if  (( score < 65 )); then
        recordError "[ERROR]" "$orig_module" "$license" "$score" "$url"
        continue
      fi

      result="[OK]"
      if  (( score < 75 )); then
        result="[WARN]"
      fi
      printf "%-7s %-70s %-25s %-10s %s\n" "$result" "$orig_module" "$license" "$score" "$url"

      sleep 0.1s
  done

  # no failures left, nothing to retry
  if [[ ${#retry_modules[@]} -eq 0 ]]; then
    break
  fi

  # retry only the failed modules in the next iteration
  modules=("${retry_modules[@]}")
  retry_modules=()
done


if [[ -s "$ERRORS_FILE" ]]; then
  echo "==================================================="
  cat "$ERRORS_FILE"
  exit 1
fi

echo "[INFO] All dependencies are defined correctly."
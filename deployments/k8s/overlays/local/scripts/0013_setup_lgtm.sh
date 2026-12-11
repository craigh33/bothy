#!/bin/bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
LGTM_DIR="$SCRIPT_DIR/../lgtm"
K8S_NAMESPACE="${K8S_NAMESPACE:-bothy}"
KIND_CLUSTER_NAME="${KIND_CLUSTER_NAME:-bothy}"
EXPECTED_K8S_CONTEXT="${EXPECTED_K8S_CONTEXT:-kind-$KIND_CLUSTER_NAME}"

kubectl --context "$EXPECTED_K8S_CONTEXT" -n "$K8S_NAMESPACE" apply -k "$(dirname "$DEV_SELECTION")/addons/lgtm"
kubectl --context "$EXPECTED_K8S_CONTEXT" -n "$K8S_NAMESPACE" \
  rollout status deployment/lgtm --timeout=300s
kubectl --context "$EXPECTED_K8S_CONTEXT" -n "$K8S_NAMESPACE" \
  rollout status deployment/alloy --timeout=180s
if jq -e '.addons | index("ministack") != null' "$DEV_SELECTION" >/dev/null; then
  kubectl --context "$EXPECTED_K8S_CONTEXT" -n "$K8S_NAMESPACE" rollout status daemonset/vector --timeout=180s
fi

echo "Grafana LGTM setup complete."

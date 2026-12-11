#!/bin/bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
VALKEY_DIR="$SCRIPT_DIR/../valkey"
K8S_NAMESPACE="${K8S_NAMESPACE:-bothy}"
KIND_CLUSTER_NAME="${KIND_CLUSTER_NAME:-bothy}"
EXPECTED_K8S_CONTEXT="${EXPECTED_K8S_CONTEXT:-kind-$KIND_CLUSTER_NAME}"

kubectl --context "$EXPECTED_K8S_CONTEXT" -n "$K8S_NAMESPACE" apply -f "$VALKEY_DIR/resources/pvc.yaml"
kubectl --context "$EXPECTED_K8S_CONTEXT" -n "$K8S_NAMESPACE" apply -k "$(dirname "$DEV_SELECTION")/addons/valkey"
kubectl --context "$EXPECTED_K8S_CONTEXT" -n "$K8S_NAMESPACE" \
  rollout status deployment/valkey --timeout=180s

echo "Valkey setup complete."

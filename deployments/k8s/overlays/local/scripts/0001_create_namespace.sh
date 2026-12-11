#!/bin/bash
set -euo pipefail

K8S_NAMESPACE="${K8S_NAMESPACE:-bothy}"
KIND_CLUSTER_NAME="${KIND_CLUSTER_NAME:-bothy}"
EXPECTED_K8S_CONTEXT="${EXPECTED_K8S_CONTEXT:-kind-$KIND_CLUSTER_NAME}"

kubectl --context "$EXPECTED_K8S_CONTEXT" create namespace "$K8S_NAMESPACE" --dry-run=client -o yaml | \
  kubectl --context "$EXPECTED_K8S_CONTEXT" apply -f -
kubectl --context "$EXPECTED_K8S_CONTEXT" wait --for=jsonpath='{.status.phase}'=Active namespace/"$K8S_NAMESPACE" --timeout=60s

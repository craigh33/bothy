#!/bin/bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
CLUSTER_NAME="${SELECTED_CLUSTER_NAME:-${KIND_CLUSTER_NAME:-bothy}}"
KIND_CONTEXT="kind-$CLUSTER_NAME"
KIND_CONFIG="${KIND_CONFIG:-$ROOT_DIR/deployments/k8s/overlays/local/resources/kind-config.yaml}"
APPLE_CLUSTER_MEMORY="${APPLE_CLUSTER_MEMORY:-4g}"
APPLE_STORAGE_DIR="$ROOT_DIR/deployments/k8s/overlays/local/apple-storage"

context_cluster() {
  kubectl config view -o json | jq -r --arg name "$1" \
    '.contexts[]? | select(.name == $name) | .context.cluster'
}

check_context_owner() {
  local context="$1" cluster="$2" other_cluster="${3:-}" owner
  owner="$(context_cluster "$context")" || return
  if [ -n "$owner" ] && [ "$owner" != "$cluster" ] && [ "$owner" != "$other_cluster" ]; then
    echo "Kubernetes context $context points to $owner and cannot be replaced by Bothy." >&2
    return 1
  fi
  printf '%s\n' "$owner"
}

require_apple_context() {
  local owner
  owner="$(context_cluster "$CLUSTER_NAME")"
  if [ "$owner" != "$CLUSTER_NAME" ]; then
    echo "Expected the $CLUSTER_NAME Kubernetes context to point to the Apple cluster." >&2
    return 1
  fi
}

delete_apple_cluster() {
  if ! command -v container >/dev/null; then
    echo "Install Apple Container 1.7.1 or later to manage the Bothy Apple cluster." >&2
    return 1
  fi

  local clusters owner
  if ! clusters="$(container cluster list --quiet)"; then
    echo "Could not list Apple Container clusters. Use Apple Container 1.7.1 or later and run 'container system start'." >&2
    return 1
  fi
  if ! grep -Fxq -- "$CLUSTER_NAME" <<< "$clusters"; then
    return 0
  fi

  owner="$(context_cluster "$CLUSTER_NAME")"
  if [ -n "$owner" ] && [ "$owner" != "$CLUSTER_NAME" ]; then
    # Apple Container deletes the kubeconfig entry by name, even when Kind owns it.
    (
      temporary_config="$(mktemp -d "${TMPDIR:-/tmp}/bothy-kubeconfig.XXXXXX")"
      trap 'rm -rf "$temporary_config"' EXIT
      KUBECONFIG="$temporary_config/config" container cluster delete --name "$CLUSTER_NAME"
    )
  else
    container cluster delete --name "$CLUSTER_NAME"
  fi
}

case "${BOTHY_CLUSTER:-kind}:${1:-}" in
  kind:setup)
    check_context_owner "$KIND_CONTEXT" "$KIND_CONTEXT" >/dev/null
    clusters="$(kind get clusters)"
    if grep -Fxq -- "$CLUSTER_NAME" <<< "$clusters"; then
      kind export kubeconfig --name "$CLUSTER_NAME" --kubeconfig "$KUBECONFIG"
    else
      kind create cluster --name "$CLUSTER_NAME" --kubeconfig "$KUBECONFIG" --config "$KIND_CONFIG"
    fi
    ;;
  kind:delete)
    check_context_owner "$KIND_CONTEXT" "$KIND_CONTEXT" >/dev/null
    kind delete cluster --name "$CLUSTER_NAME"
    ;;
  apple:setup)
    check_context_owner "$CLUSTER_NAME" "$CLUSTER_NAME" >/dev/null
    clusters="$(container cluster list --quiet)"
    if ! grep -Fxq -- "$CLUSTER_NAME" <<< "$clusters"; then
      container cluster create --name "$CLUSTER_NAME" --memory "$APPLE_CLUSTER_MEMORY"
    fi
    require_apple_context
    ;;
  apple:storage)
    require_apple_context
    kubectl --context "$CLUSTER_NAME" apply -k "$APPLE_STORAGE_DIR"
    kubectl --context "$CLUSTER_NAME" --namespace local-path-storage \
      rollout status deployment/local-path-provisioner --timeout=180s
    ;;
  apple:reclamation)
    require_apple_context
    source "$ROOT_DIR/scripts/cluster_runtime.sh"
    nodes="$(EXPECTED_K8S_CONTEXT="$CLUSTER_NAME" cluster_nodes)"
    while IFS= read -r node; do
      container exec -i "$node" sh -eu < "$ROOT_DIR/scripts/configure_apple_storage.sh"
      reclaim_apple_node_space "$node"
    done <<< "$nodes"
    ;;
  kind:reclamation) ;;
  apple:delete)
    delete_apple_cluster
    ;;
  *)
    echo "Usage: BOTHY_CLUSTER=kind|apple bash $0 setup|storage|reclamation|delete" >&2
    exit 1
    ;;
esac

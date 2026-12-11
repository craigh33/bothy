#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
mkdir -p .bothy
saved_backend=kind
saved_name=bothy
if [[ -s .bothy/cluster ]]; then
  read -r saved_backend saved_name < .bothy/cluster
fi
export BOTHY_CLUSTER="${CLUSTER:-$saved_backend}"
export SELECTED_CLUSTER_NAME="${CLUSTER_NAME:-$saved_name}"
[[ "$SELECTED_CLUSTER_NAME" =~ ^[a-z0-9]([a-z0-9-]*[a-z0-9])?$ ]] || { echo "Invalid cluster name" >&2; exit 1; }
export KIND_CLUSTER_NAME="$SELECTED_CLUSTER_NAME"
export KUBECONFIG="$PWD/.bothy/${BOTHY_CLUSTER}-${SELECTED_CLUSTER_NAME}.kubeconfig"
export BOTHY_IMAGE_BACKEND=docker
case "$BOTHY_CLUSTER" in
  kind) export EXPECTED_K8S_CONTEXT="kind-$SELECTED_CLUSTER_NAME" ;;
  apple)
    export EXPECTED_K8S_CONTEXT="$SELECTED_CLUSTER_NAME"
    export BOTHY_IMAGE_BACKEND="${APPLE_IMAGE_BACKEND:-apple}"
    [[ "$BOTHY_IMAGE_BACKEND" = apple || "$BOTHY_IMAGE_BACKEND" = docker ]] || exit 2
    export BOTHY_LOCAL_REGISTRY="127.0.0.1:${APPLE_REGISTRY_PORT:-5526}"
    ;;
  *) echo 'Use CLUSTER=kind or CLUSTER=apple.' >&2; exit 2 ;;
esac
exec "$@"

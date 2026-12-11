#!/bin/bash
# Shared by the infrastructure setup and Skaffold image loading scripts.

BOTHY_CLUSTER="${BOTHY_CLUSTER:-kind}"
BOTHY_IMAGE_BACKEND="${BOTHY_IMAGE_BACKEND:-docker}"
KIND_CLUSTER_NAME="${KIND_CLUSTER_NAME:-bothy}"
case "$BOTHY_CLUSTER" in
  kind) EXPECTED_K8S_CONTEXT="${EXPECTED_K8S_CONTEXT:-kind-$KIND_CLUSTER_NAME}" ;;
  apple) EXPECTED_K8S_CONTEXT="${EXPECTED_K8S_CONTEXT:-${SELECTED_CLUSTER_NAME:-bothy}}" ;;
  *) echo "Unknown Bothy cluster backend: $BOTHY_CLUSTER" >&2; return 1 ;;
esac

cluster_nodes() {
  local nodes
  if [ "$BOTHY_CLUSTER" = apple ]; then
    nodes="$(kubectl --context "$EXPECTED_K8S_CONTEXT" get nodes -o jsonpath='{range .items[*]}{.metadata.name}{"\n"}{end}')" || return
  else
    nodes="$(kind get nodes --name "$KIND_CLUSTER_NAME")" || return
  fi
  if [ -z "$nodes" ]; then
    echo "No nodes found for Bothy cluster $EXPECTED_K8S_CONTEXT." >&2
    return 1
  fi
  printf '%s\n' "$nodes"
}

node_exec() {
  if [ "$BOTHY_CLUSTER" = apple ]; then
    container exec "$@"
  else
    docker exec "$@"
  fi
}

reclaim_apple_node_space() {
  # Commit recent deletions to the ext4 journal before the trim scans for free blocks.
  container exec "$1" sync -f / || echo "Could not flush the filesystem on $1." >&2
  container clean "$1" >/dev/null || echo "Could not reclaim unused disk space on $1." >&2
}

node_platform() {
  kubectl --context "$EXPECTED_K8S_CONTEXT" get node "$1" \
    -o jsonpath='{.status.nodeInfo.operatingSystem}/{.status.nodeInfo.architecture}'
}

node_snapshotter() {
  local node="$1"
  if [ "$BOTHY_CLUSTER" = kind ]; then
    echo overlayfs
    return
  fi

  # Use the snapshotter actually selected by Kubernetes for its containers.
  node_exec "$node" sh -eu -c '
    id="$(ctr --namespace=k8s.io containers list --quiet | head -n1)"
    test -n "$id"
    ctr --namespace=k8s.io containers info "$id"
  ' | jq -er '.Snapshotter | select(type == "string" and length > 0)' || {
    echo "Could not determine the Kubernetes snapshotter on $node." >&2
    return 1
  }
}

node_has_image() {
  local node="$1" reference="$2" snapshotter="$3" ready_reference
  if [[ "$reference" != */* ]]; then
    reference="docker.io/library/$reference"
  fi
  ready_reference="$(node_exec "$node" ctr --namespace=k8s.io images check \
    --quiet --snapshotter="$snapshotter" "name==$reference" 2>/dev/null)" || return 1
  [ "$ready_reference" = "$reference" ]
}

import_apple_image() (
  local node="$1" platform="$2" reference="$3" digest_alias="$4"
  shift 4
  local archive_dir runtime_dir node_dir=""
  archive_dir="$(mktemp -d "${TMPDIR:-/tmp}/bothy-image.XXXXXX")" || return

  cleanup_archive() {
    rm -rf -- "$archive_dir"
    if [ -n "$node_dir" ] && container exec "$node" rm -rf -- "$node_dir"; then
      # Return the deleted archive's disk blocks to macOS.
      reclaim_apple_node_space "$node"
    fi
  }
  trap cleanup_archive EXIT

  # Copy a completed archive instead of streaming it through Apple exec stdin.
  if [ "$BOTHY_IMAGE_BACKEND" = apple ]; then
    container image save --platform "$platform" --output "$archive_dir/image.tar" "$reference" || return
    if [ "$platform" = linux/amd64 ] && [ -n "$digest_alias" ]; then
      runtime_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)" || return
      "${PYTHON:-python3}" "$runtime_dir/flatten_apple_archive.py" \
        "$archive_dir/image.tar" "${digest_alias##*@}" || return
    fi
  else
    docker image save --platform "$platform" --output "$archive_dir/image.tar" "$reference" || return
  fi
  # The node's /tmp is a tmpfs, which container cp does not see.
  node_dir="$(container exec "$node" mktemp -d /var/tmp/bothy-image.XXXXXX)" || return
  container cp "$archive_dir/image.tar" "$node:$node_dir/" >/dev/null || return
  container exec "$node" ctr --namespace=k8s.io images import "$@" "$node_dir/image.tar" || return
)

import_node_image() {
  local node="$1" platform="$2" reference="$3" digest_alias="${4:-}"
  local snapshotter
  local options=(--platform "$platform")

  snapshotter="$(node_snapshotter "$node")" || return
  # Skaffold's local content-derived tags are safe to reuse once unpacked.
  if [ "$BOTHY_CLUSTER" = apple ] && [ -z "$digest_alias" ] &&
    [[ "$reference" =~ :[0-9a-f]{64}$ ]] &&
    node_has_image "$node" "$reference" "$snapshotter"; then
    return 0
  fi
  if [ -n "$digest_alias" ]; then
    options+=(--digests)
  fi

  if [ "$BOTHY_CLUSTER" = apple ]; then
    import_apple_image "$node" "$platform" "$reference" "$digest_alias" \
      --local "${options[@]}" --snapshotter="$snapshotter" || return
  else
    docker image save --platform "$platform" "$reference" | \
      node_exec -i "$node" ctr --namespace=k8s.io images import \
        "${options[@]}" --snapshotter="$snapshotter" - || return
  fi
  if [ -n "$digest_alias" ] && [ "$reference" != "$digest_alias" ]; then
    node_exec "$node" ctr --namespace=k8s.io images tag --force "$reference" "$digest_alias"
  fi
}

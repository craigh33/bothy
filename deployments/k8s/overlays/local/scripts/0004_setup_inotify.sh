#!/bin/bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
source "$SCRIPT_DIR/../../../../../scripts/cluster_runtime.sh"
nodes="$(cluster_nodes)"

for node in $nodes; do
  node_exec "$node" sh -eu -c '
    instances="$(sysctl -n fs.inotify.max_user_instances)"
    if [ "$instances" -lt 512 ]; then
      sysctl -w fs.inotify.max_user_instances=512
    fi
  '
done

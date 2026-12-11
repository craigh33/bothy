#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
bash scripts/cluster_lifecycle.sh setup
selection="$(mktemp .bothy/cluster.XXXXXX)"
printf '%s %s\n' "$BOTHY_CLUSTER" "$SELECTED_CLUSTER_NAME" > "$selection"
mv "$selection" .bothy/cluster
if [[ "$BOTHY_CLUSTER" = apple ]]; then
  bash scripts/cluster_lifecycle.sh reclamation
  bash scripts/cluster_lifecycle.sh storage
fi
bash scripts/setup_addon.sh namespace
addons="$(jq -r '.addons[]' "$DEV_SELECTION")"
while IFS= read -r addon; do
  if [[ -n "$addon" ]]; then bash scripts/setup_addon.sh "$addon"; fi
done <<< "$addons"

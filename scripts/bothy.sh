#!/usr/bin/env bash
set -euo pipefail
action="$1"
overlay_root=deployments/k8s/overlays
if [[ "$action" = dev-config || "$action" = dev-prepare ]]; then
  output="$overlay_root/.local-dev"
else
  output="$(mktemp -d "$overlay_root/.bothy-XXXXXXXX")"
  trap 'rm -rf -- "$output"' EXIT
fi
export DEV_SELECTION="$PWD/$output/selection.json"
args=("$DEV_CONFIG")
if [[ -n "${DEV_FLAGS:-}" ]]; then
  read -r -a flags <<< "$DEV_FLAGS"
  args+=("${flags[@]}")
fi
if [[ "$action" = dev || "$action" = run ]]; then args+=(--runtime); fi
"$PYTHON" scripts/configure_dev.py "${args[@]}"
case "$action" in
  dev-config) ;;
  setup) bash scripts/setup_cluster.sh ;;
  render|build) bash scripts/run_skaffold.sh "$action" ;;
  dev|run|dev-prepare)
    bash scripts/cluster_lifecycle.sh reclamation
    bash scripts/prepare_deployments.sh
    if [[ "$action" != dev-prepare ]]; then bash scripts/run_skaffold.sh "$action"; fi
    ;;
  *) bash scripts/setup_addon.sh "$action" ;;
esac

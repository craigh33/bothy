#!/usr/bin/env bash
set -euo pipefail
config="$(dirname "$DEV_SELECTION")/skaffold.yaml"
# Skaffold resolves paths relative to the config file. Read it on stdin from the repository root.
sk() { skaffold "$@" -f - < "$config"; }
opts=()
if [[ "$BOTHY_IMAGE_BACKEND" = apple ]] && jq -e '.build | length > 0' "$DEV_SELECTION" >/dev/null; then
  opts+=(--default-repo "$BOTHY_LOCAL_REGISTRY")
  if [[ "$1" != render ]]; then bash scripts/start_apple_registry.sh; fi
fi
case "$1" in
  render) sk render --offline --digest-source=none ;;
  build) sk build -m local-dev --kube-context "$EXPECTED_K8S_CONTEXT" ${opts[@]+"${opts[@]}"} ;;
  dev|run)
    stages="$(jq -r '.stages[]' "$DEV_SELECTION")"
    while IFS= read -r stage; do
      if [[ -n "$stage" ]]; then sk run -m "$stage" --kube-context "$EXPECTED_K8S_CONTEXT"; fi
    done <<< "$stages"
    if [[ "$1" = dev ]]; then opts+=(--port-forward=user); fi
    if [[ "$1" = dev && "$BOTHY_IMAGE_BACKEND" = apple ]]; then opts+=(--no-prune); fi
    sk "$1" -m local-dev --kube-context "$EXPECTED_K8S_CONTEXT" ${opts[@]+"${opts[@]}"}
    ;;
  *) exit 2 ;;
esac

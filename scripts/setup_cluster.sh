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
if [[ -n "${BOTHY_WORKSPACE:-}" ]]; then
  kube=(kubectl --context "$EXPECTED_K8S_CONTEXT")
  owner="$("${kube[@]}" get namespace "$K8S_NAMESPACE" --ignore-not-found -o 'jsonpath={.metadata.labels.bothy\.dev/workspace}')"
  if [[ -z "$owner" ]]; then
    "${kube[@]}" create namespace "$K8S_NAMESPACE" --dry-run=client -o json |
      jq --arg owner "$BOTHY_WORKSPACE" '.metadata.labels["bothy.dev/workspace"] = $owner' |
      "${kube[@]}" create -f -
  elif [[ "$owner" != "$BOTHY_WORKSPACE" ]]; then
    echo "Another workspace owns $K8S_NAMESPACE" >&2
    exit 1
  fi
else
  bash scripts/setup_addon.sh namespace
fi
addons="$(jq -r '.addons[]' "$DEV_SELECTION")"
while IFS= read -r addon; do
  if [[ -n "$addon" ]]; then bash scripts/setup_addon.sh "$addon"; fi
done <<< "$addons"
while IFS= read -r addon; do
  kubectl --context "$EXPECTED_K8S_CONTEXT" -n "$K8S_NAMESPACE" apply -k "$(dirname "$DEV_SELECTION")/addons/$addon"
  kubectl --context "$EXPECTED_K8S_CONTEXT" -n "$K8S_NAMESPACE" rollout status "deployment/$addon" --timeout=300s
done < <(jq -r '.extensions[]?' "$DEV_SELECTION")

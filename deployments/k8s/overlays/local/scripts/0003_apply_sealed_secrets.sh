#!/usr/bin/env bash
set -euo pipefail
names="$(jq -r '.secrets | keys[]' "$DEV_SELECTION")"
while IFS= read -r name; do
  [[ -n "$name" ]] || continue
  path="$(jq -er --arg name "$name" '.secrets[$name]' "$DEV_SELECTION")"
  kubectl --context "$EXPECTED_K8S_CONTEXT" -n "$K8S_NAMESPACE" create secret generic "$name" \
    --from-env-file="$path" --dry-run=client -o json |
    kubeseal --context "$EXPECTED_K8S_CONTEXT" --format yaml --scope strict \
      --controller-name "${SEALED_SECRETS_CONTROLLER_NAME:-sealed-secrets-controller}" \
      --controller-namespace "${SEALED_SECRETS_NAMESPACE:-kube-system}" |
    kubectl --context "$EXPECTED_K8S_CONTEXT" -n "$K8S_NAMESPACE" apply -f -
  kubectl --context "$EXPECTED_K8S_CONTEXT" -n "$K8S_NAMESPACE" wait \
    --for=condition=Synced "sealedsecret/$name" --timeout=60s
done <<< "$names"

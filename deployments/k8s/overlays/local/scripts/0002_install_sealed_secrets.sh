#!/bin/bash
set -euo pipefail

SEALED_SECRETS_VERSION="${SEALED_SECRETS_VERSION:-v0.28.0}"
SEALED_SECRETS_NAMESPACE="${SEALED_SECRETS_NAMESPACE:-kube-system}"
SEALED_SECRETS_CONTROLLER_NAME="${SEALED_SECRETS_CONTROLLER_NAME:-sealed-secrets-controller}"
SEALED_SECRETS_URL="${SEALED_SECRETS_URL:-https://github.com/bitnami-labs/sealed-secrets/releases/download/${SEALED_SECRETS_VERSION}/controller.yaml}"
KIND_CLUSTER_NAME="${KIND_CLUSTER_NAME:-bothy}"
EXPECTED_K8S_CONTEXT="${EXPECTED_K8S_CONTEXT:-kind-${KIND_CLUSTER_NAME}}"

if ! command -v kubectl >/dev/null 2>&1; then
  echo "kubectl could not be found"
  exit 1
fi

kubectl --context "$EXPECTED_K8S_CONTEXT" get nodes >/dev/null

kubectl --context "$EXPECTED_K8S_CONTEXT" apply -f "$SEALED_SECRETS_URL"
kubectl --context "$EXPECTED_K8S_CONTEXT" wait --for=condition=Established crd/sealedsecrets.bitnami.com --timeout=180s
echo "waiting to stabilize..."
sleep 10
kubectl --context "$EXPECTED_K8S_CONTEXT" -n "$SEALED_SECRETS_NAMESPACE" rollout status deployment/"$SEALED_SECRETS_CONTROLLER_NAME" --timeout=240s
if ! kubectl --context "$EXPECTED_K8S_CONTEXT" -n "$SEALED_SECRETS_NAMESPACE" wait \
  --for=condition=ready pod \
  -l name="$SEALED_SECRETS_CONTROLLER_NAME" \
  --timeout=120s; then
  kubectl --context "$EXPECTED_K8S_CONTEXT" -n "$SEALED_SECRETS_NAMESPACE" wait \
    --for=condition=ready pod \
    -l app.kubernetes.io/name=sealed-secrets \
    --timeout=120s
fi
kubectl --context "$EXPECTED_K8S_CONTEXT" get crd sealedsecrets.bitnami.com >/dev/null
echo "sealed-secrets installed successfully"

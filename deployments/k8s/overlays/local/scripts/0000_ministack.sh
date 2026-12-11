#!/bin/bash
K8S_NAMESPACE="${K8S_NAMESPACE:-bothy}"
KIND_CLUSTER_NAME="${KIND_CLUSTER_NAME:-bothy}"
EXPECTED_K8S_CONTEXT="${EXPECTED_K8S_CONTEXT:-kind-$KIND_CLUSTER_NAME}"
export AWS_ACCESS_KEY_ID=test
export AWS_SECRET_ACCESS_KEY=test
unset AWS_SESSION_TOKEN AWS_PROFILE AWS_DEFAULT_PROFILE
export AWS_REGION=eu-west-1
export AWS_PAGER=""

kubectl --context "$EXPECTED_K8S_CONTEXT" -n "$K8S_NAMESPACE" \
  rollout status deployment/ministack --timeout=300s

port_forward_log="$(mktemp "${TMPDIR:-/tmp}/bothy-ministack.XXXXXX")"
kubectl --context "$EXPECTED_K8S_CONTEXT" -n "$K8S_NAMESPACE" \
  port-forward --address=127.0.0.1 service/ministack :4566 > "$port_forward_log" 2>&1 &
port_forward_pid=$!
cleanup_ministack() {
  kill "$port_forward_pid" 2>/dev/null || true
  wait "$port_forward_pid" 2>/dev/null || true
  rm -f "$port_forward_log"
}
trap cleanup_ministack EXIT

local_port=""
for attempt in {1..30}; do
  local_port="$(sed -n 's/^Forwarding from 127\.0\.0\.1:\([0-9]*\) -> 4566$/\1/p' "$port_forward_log")"
  if [ -n "$local_port" ]; then
    break
  fi
  if ! kill -0 "$port_forward_pid" 2>/dev/null; then
    cat "$port_forward_log" >&2
    exit 1
  fi
  sleep 1
done
if [ -z "$local_port" ]; then
  echo "Timed out connecting to MiniStack." >&2
  exit 1
fi

aws_local() {
  aws --endpoint-url "http://127.0.0.1:$local_port" --region "$AWS_REGION" "$@"
}

#!/usr/bin/env bash
set -euo pipefail
: "${SEED_FILE:?Set SEED_FILE to a local SQL file}"
kubectl --context "$EXPECTED_K8S_CONTEXT" -n "$K8S_NAMESPACE" exec -i deployment/postgres -- sh -eu -c '
  export PGPASSWORD="$POSTGRES_PASSWORD"
  exec psql -h 127.0.0.1 -U "$POSTGRES_USER" -d "$1" --set=ON_ERROR_STOP=1 --file=-
' sh "${POSTGRES_DATABASE:-postgres}" < "$SEED_FILE"

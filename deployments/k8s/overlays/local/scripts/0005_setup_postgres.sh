#!/usr/bin/env bash
set -euo pipefail
kube=(kubectl --context "$EXPECTED_K8S_CONTEXT" -n "$K8S_NAMESPACE")
if [[ "$1" = postgres ]]; then
  if [[ -z "$("${kube[@]}" get secret bothy-database --ignore-not-found -o name)" ]]; then
    # Keep the generated local password off the process command line and terminal.
    "${PYTHON:-python3}" -c 'import secrets; print("PGUSER=postgres\nPGPASSWORD=" + secrets.token_urlsafe(36))' |
      "${kube[@]}" create secret generic bothy-database --from-env-file=/dev/stdin
  fi
  "${kube[@]}" apply -f "$(dirname "$0")/../postgres/resources/pvc.yaml"
  "${kube[@]}" apply -k "$(dirname "$DEV_SELECTION")/addons/postgres"
  "${kube[@]}" rollout status deployment/postgres --timeout=300s
  exit
fi
: "${POSTGRES_DUMP:?Set POSTGRES_DUMP to a local pg_dump custom archive}"
db="${POSTGRES_DATABASE:-postgres}"
"${kube[@]}" exec -i deployment/postgres -- sh -eu -c '
  export PGPASSWORD="$POSTGRES_PASSWORD"
  pg_restore --host=127.0.0.1 --username="$POSTGRES_USER" --dbname="$1" \
    --clean --if-exists --no-owner --no-privileges --single-transaction
' sh "$db" < "$POSTGRES_DUMP"
if [[ -n "${POST_RESTORE_SQL:-}" ]]; then
  SEED_FILE="$POST_RESTORE_SQL" bash "$(dirname "$0")/0014_seed_sql.sh"
fi
"${kube[@]}" exec deployment/postgres -- sh -eu -c '
  PGPASSWORD="$POSTGRES_PASSWORD" psql -h 127.0.0.1 -U "$POSTGRES_USER" -d "$1" -v ON_ERROR_STOP=1 -c ANALYZE
' sh "$db"
bash scripts/cluster_lifecycle.sh reclamation

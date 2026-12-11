#!/usr/bin/env bash
set -euo pipefail
databases="$(jq -r '.databases[]' "$DEV_SELECTION")"
while IFS= read -r db; do
  [[ -n "$db" ]] || continue
  kubectl --context "$EXPECTED_K8S_CONTEXT" -n "$K8S_NAMESPACE" exec -i deployment/postgres -- sh -eu -c '
    export PGPASSWORD="$POSTGRES_PASSWORD"
    psql -h 127.0.0.1 -U "$POSTGRES_USER" -d postgres -v ON_ERROR_STOP=1 --set=db="$1"
  ' sh "$db" <<'SQL'
SELECT format('CREATE DATABASE %I', :'db')
WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = :'db') \gexec
SQL
done <<< "$databases"

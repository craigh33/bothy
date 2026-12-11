#!/bin/bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
UNLEASH_DIR="$SCRIPT_DIR/../unleash"
K8S_NAMESPACE="${K8S_NAMESPACE:-bothy}"
KIND_CLUSTER_NAME="${KIND_CLUSTER_NAME:-bothy}"
EXPECTED_K8S_CONTEXT="${EXPECTED_K8S_CONTEXT:-kind-$KIND_CLUSTER_NAME}"

kubectl --context "$EXPECTED_K8S_CONTEXT" -n "$K8S_NAMESPACE" \
  rollout status deployment/postgres --timeout=180s

echo "Ensuring the unleash database exists..."
kubectl --context "$EXPECTED_K8S_CONTEXT" -n "$K8S_NAMESPACE" exec -i deployment/postgres -- sh -eu <<'SH'
export PGPASSWORD="$POSTGRES_PASSWORD"
exists="$(psql --host=127.0.0.1 --username="$POSTGRES_USER" --dbname=postgres \
  --tuples-only --no-align --set=ON_ERROR_STOP=1 \
  --command="SELECT 1 FROM pg_database WHERE datname = 'unleash'")"
if [ "$exists" != 1 ]; then
  createdb --host=127.0.0.1 --username="$POSTGRES_USER" unleash
fi
SH

kubectl --context "$EXPECTED_K8S_CONTEXT" -n "$K8S_NAMESPACE" apply -k "$(dirname "$DEV_SELECTION")/addons/unleash"
kubectl --context "$EXPECTED_K8S_CONTEXT" -n "$K8S_NAMESPACE" \
  rollout status deployment/unleash --timeout=300s

echo "Configuring feature flags..."
kubectl --context "$EXPECTED_K8S_CONTEXT" -n "$K8S_NAMESPACE" exec -i deployment/unleash -- node --input-type=module - "$(jq -c '.flags // {}' "$DEV_SELECTION")" <<'JS'
const flags = JSON.parse(process.argv[2]);
const base = 'http://127.0.0.1:4242/api/admin/projects/default/features';
for (const name of Object.keys(flags)) {
  const existing = await fetch(`${base}/${name}`);
  const isNew = existing.status === 404;
  let feature;
  if (existing.ok) {
    feature = await existing.json();
  } else {
    if (existing.status !== 404) throw new Error(`Checking ${name}: ${existing.status}`);
    const created = await fetch(base, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ name, type: 'release' }),
    });
    if (!created.ok) throw new Error(`Creating ${name}: ${created.status} ${await created.text()}`);
    const details = await fetch(`${base}/${name}`);
    if (!details.ok) throw new Error(`Reading ${name}: ${details.status}`);
    feature = await details.json();
  }

  const development = feature.environments.find(environment => environment.name === 'development');
  if (!development.enabled && development.strategies.length === 0) {
    const strategy = await fetch(`${base}/${name}/environments/development/strategies`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ name: 'default', parameters: {} }),
    });
    if (!strategy.ok) throw new Error(`Configuring ${name}: ${strategy.status} ${await strategy.text()}`);
  }

  if (isNew && flags[name]) {
    const enabled = await fetch(`${base}/${name}/environments/development/on`, { method: 'POST' });
    if (!enabled.ok) throw new Error(`Enabling ${name}: ${enabled.status} ${await enabled.text()}`);
  }
}
console.log(`${Object.keys(flags).length} feature flags available; existing enablement preserved.`);
JS
echo "Unleash setup complete."

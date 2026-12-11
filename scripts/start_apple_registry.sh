#!/bin/bash
set -euo pipefail

registry=bothy-dev-registry
label=dev.bothy.build-registry
address="${BOTHY_LOCAL_REGISTRY:?Missing Bothy build registry address}"

if ! metadata="$(container inspect "$registry" 2>/dev/null)"; then
  config_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")/resources/zot" && pwd)"
  cache_dir="$HOME/Library/Caches/Bothy/registry"
  mkdir -p "$cache_dir"
  container create --name "$registry" --label "$label=$address" \
    --cpus 1 --memory 512m \
    --volume "$config_dir:/etc/bothy:ro" --volume "$cache_dir:/var/lib/zot" \
    --publish "$address:5000" ghcr.io/project-zot/zot-linux-arm64:v2.1.23 \
    serve /etc/bothy/config.json >/dev/null
  metadata="$(container inspect "$registry")"
fi

if ! jq -e --arg label "$label" --arg address "$address" \
  '.[0].configuration.labels[$label] == $address' <<< "$metadata" >/dev/null; then
  echo "Container $registry already exists with a different configuration." >&2
  exit 1
fi

if [ "$(jq -r '.[0].status.state' <<< "$metadata")" != running ]; then
  container start "$registry" >/dev/null
fi

for attempt in {1..20}; do
  if curl --fail --silent --max-time 1 "http://$address/v2/" >/dev/null; then
    exit 0
  fi
  sleep 1
done

echo "Bothy's build registry did not become ready at $address." >&2
exit 1

#!/usr/bin/env bash
set -euo pipefail
source scripts/cluster_runtime.sh
if jq -e '.functions | any(.[]; .artifact != null)' "$DEV_SELECTION" >/dev/null; then
  source deployments/k8s/overlays/local/scripts/0000_ministack.sh
  "$PYTHON" scripts/fetch_lambda_artifacts.py "$DEV_SELECTION" "http://127.0.0.1:$local_port"
fi
count="$(jq '.preload | length' "$DEV_SELECTION")"
for ((i=0; i<count; i++)); do
  entry="$(jq -c ".preload[$i]" "$DEV_SELECTION")"
  platform="$(jq -er .platform <<< "$entry")"
  repository="$(jq -er .image.newName <<< "$entry")"
  digest="$(jq -r '.image.digest // empty' <<< "$entry")"
  reference="$repository:$(jq -r '.image.newTag // "latest"' <<< "$entry")"
  if [[ -n "$digest" ]]; then reference="$repository@$digest"; fi
  if [[ "$BOTHY_IMAGE_BACKEND" = apple ]]; then
    container image pull --platform "$platform" "$reference"
    digest="$(container image inspect "$reference" | jq -er --arg arch "${platform#linux/}" \
      '.[0].variants[] | select(.platform.os == "linux" and .platform.architecture == $arch) | .digest' | head -1)"
  else
    if [[ -z "$digest" ]]; then
      digest="$(docker buildx imagetools inspect --format '{{json .Manifest}}' "$reference" | \
        jq -er --arg arch "${platform#linux/}" '[.manifests[]? | select(.platform.os == "linux" and .platform.architecture == $arch)][0].digest // .digest')"
    fi
    docker pull --platform "$platform" "$repository@$digest"
    if [[ "$reference" != *@* ]]; then docker tag "$repository@$digest" "$reference"; fi
  fi
  nodes="$(cluster_nodes)"
  for node in $nodes; do
    snapshotter="$(node_snapshotter "$node")"
    if ! node_has_image "$node" "$repository@$digest" "$snapshotter"; then
      import_node_image "$node" "$platform" "$reference" "$repository@$digest"
    fi
  done
  "$PYTHON" scripts/resolve_overlay.py "$(jq -er .dir <<< "$entry")" --digest "$digest"
done

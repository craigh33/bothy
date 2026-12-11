#!/bin/bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
source "$SCRIPT_DIR/cluster_runtime.sh"

python="$1"
shift

# Skaffold passes the final manifests on stdin, including tags from its build cache.
images="$("$python" -c '
import sys
import yaml

projects = set(sys.argv[1:])
images = {}
for manifest in yaml.safe_load_all(sys.stdin):
    if not manifest or manifest["kind"] != "Deployment":
        continue
    project = manifest["metadata"]["name"]
    if project in projects:
        containers = manifest["spec"]["template"]["spec"]["containers"]
        for container in containers:
            if container["name"] == project:
                images[project] = container["image"]

for project in sys.argv[1:]:
    image = images.get(project)
    if not image or image == project:
        sys.exit(f"Skaffold did not render a built image for {project}.")
    print(image)
' "$@")"

images_to_load=()
while IFS= read -r image; do
  images_to_load+=("$image")
done <<< "$images"

if [ "$BOTHY_CLUSTER" = kind ]; then
  kind load docker-image --name "$KIND_CLUSTER_NAME" "${images_to_load[@]}"
  exit
fi

load_registry_image() {
  local node="$1" platform="$2" image="$3"
  local registry="${BOTHY_LOCAL_REGISTRY:?Start the Bothy Apple image registry before loading images.}"
  local pull_reference="$image" snapshotter registry_ip

  if [[ "$image" != "$registry/"* ]]; then
    echo "Expected a Bothy registry image, got $image." >&2
    return 1
  fi
  if [[ "$image" == *@* ]]; then
    local repository="${image%@*}" digest="${image##*@}"
    # Kubernetes uses the digest name even when Skaffold includes a tag.
    if [[ "${repository##*/}" == *:* ]]; then
      repository="${repository%:*}"
    fi
    pull_reference="$repository@$digest"
  fi

  snapshotter="$(node_snapshotter "$node")"
  if [[ "$pull_reference" =~ [:@][a-z0-9:]*[0-9a-f]{64}$ ]] &&
    node_has_image "$node" "$pull_reference" "$snapshotter"; then
    return
  fi

  registry_ip="$(container inspect bothy-dev-registry | jq -er '
    .[0].status.networks[] | select(.network == "default") | .ipv4Address | split("/")[0]')"
  # The host and the node use the same image name. Only the network endpoint differs.
  node_exec "$node" sh -eu -c '
    hosts=$(mktemp -d)
    trap '\''rm -rf -- "$hosts"'\'' EXIT
    mkdir "$hosts/$1"
    printf "server = \"http://%s:5000\"\n" "$2" > "$hosts/$1/hosts.toml"
    ctr --namespace=k8s.io images pull --local --hosts-dir "$hosts" \
      --platform "$3" --snapshotter "$4" "$5"
  ' sh "$registry" "$registry_ip" "$platform" "$snapshotter" "$pull_reference"
}

nodes="$(cluster_nodes)"
while IFS= read -r node; do
  platform="$(node_platform "$node")"
  for image in "${images_to_load[@]}"; do
    if [ "${BOTHY_IMAGE_BACKEND:-docker}" = apple ]; then
      load_registry_image "$node" "$platform" "$image"
    else
      import_node_image "$node" "$platform" "$image"
    fi
  done
done <<< "$nodes"

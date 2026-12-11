#!/bin/bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
platform="${PLATFORMS:-linux/arm64}"

case "$platform" in
  linux/arm64|linux/amd64) architecture="${platform#linux/}" ;;
  *) echo "CGO builds require one Linux ARM64 or AMD64 platform." >&2; exit 1 ;;
esac

runtime="ko.local/bothy-libvips:$architecture"
builder="bothy-ko-libvips:$architecture"
dockerfile="$SCRIPT_DIR/resources/ko-libvips.Dockerfile"
image_backend="${BOTHY_IMAGE_BACKEND:-docker}"

if [ "$image_backend" = apple ]; then
  registry="${BOTHY_LOCAL_REGISTRY:?Set up the Bothy Apple Container cluster first.}"
  if [[ "${PUSH_IMAGE:-}" != true || "$IMAGE" != "$registry/"* ]]; then
    echo "Apple Container CGO builds require an image in the Bothy local registry." >&2
    exit 1
  fi
  python3 "$SCRIPT_DIR/run_apple_build.py" --memory "${APPLE_BUILDER_MEMORY:-6g}" --platform "$platform" \
    --target cgo --tag "$builder" --file "$dockerfile" "$SCRIPT_DIR/resources"
else
  docker build --platform "$platform" --target runtime --tag "$runtime" --file "$dockerfile" "$SCRIPT_DIR/resources"
  docker build --platform "$platform" --target builder --tag "$builder" --file "$dockerfile" "$SCRIPT_DIR/resources"
fi

module_files="$(mktemp -d "${TMPDIR:-/tmp}/bothy-ko-modules.XXXXXX")"
container_id=""
cleanup() {
  if [ -n "$container_id" ]; then
    docker rm --force "$container_id" >/dev/null
  fi
  rm -rf "$module_files"
}
trap cleanup EXIT
cp "$BUILD_CONTEXT/go.mod" "$module_files/"
if [[ -f "$BUILD_CONTEXT/go.sum" ]]; then
  cp "$BUILD_CONTEXT/go.sum" "$module_files/"
fi

(
  cd "$module_files"
  GOWORK=off go mod download
)

module_cache="$(go env GOMODCACHE)"
mkdir -p "$module_cache"
if [ "$image_backend" = apple ]; then
  image_context="$module_files/image"
  mkdir "$image_context"
  container run --rm --platform "$platform" \
    --volume "$BUILD_CONTEXT:/workspace:ro" \
    --volume "$module_cache:/go/pkg/mod:ro" \
    --volume "$image_context:/out" \
    --workdir /workspace \
    --env CGO_ENABLED=1 \
    --env GOWORK=off \
    --env GOMODCACHE=/go/pkg/mod \
    --env GOPROXY=off \
    --env GOSUMDB=off \
    --env GOFLAGS=-mod=readonly \
    "$builder" go build -buildvcs=false -trimpath -o /out/lambda "$1"
  python3 "$SCRIPT_DIR/run_apple_build.py" --publish "$IMAGE" --memory "${APPLE_BUILDER_MEMORY:-6g}" --platform "$platform" \
    --target apple-runtime --file "$dockerfile" "$image_context"
  exit 0
fi

cat > "$module_files/ko.yaml" <<YAML
builds:
  - main: "$1"
    env:
      - CGO_ENABLED=1
      - GOWORK=off
      - GOFLAGS=-mod=readonly
YAML

container_id="$(docker create --platform "$platform" \
  --volume "$module_cache:/go/pkg/mod:ro" \
  --volume /var/run/docker.sock:/var/run/docker.sock \
  --workdir /workspace \
  --env CGO_ENABLED=1 \
  --env GOWORK=off \
  --env GOMODCACHE=/go/pkg/mod \
  --env GOPROXY=off \
  --env GOSUMDB=off \
  --env GOFLAGS=-mod=readonly \
  --env KO_CONFIG_PATH=/ko-config.yaml \
  --env KO_DEFAULTBASEIMAGE="$runtime" \
  --env KO_DOCKER_REPO=ko.local/bothy-cgo \
  "$builder" ko build --bare --platform "$platform" --tags "${IMAGE##*:}" "$1")"

docker cp "$BUILD_CONTEXT/." "$container_id:/workspace"
docker cp "$module_files/ko.yaml" "$container_id:/ko-config.yaml"
reference="$(docker start --attach "$container_id")"
if [ "$(docker inspect --format '{{.State.ExitCode}}' "$container_id")" != 0 ]; then
  exit 1
fi

docker tag "$reference" "$IMAGE"

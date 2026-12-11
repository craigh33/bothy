#!/usr/bin/env bash
set -euo pipefail
registry="${BOTHY_LOCAL_REGISTRY:?Missing local registry}"
[[ "$PUSH_IMAGE" = true && "$IMAGE" = "$registry/"* ]] || { echo 'Expected a local registry image' >&2; exit 1; }
dockerfile="$1"
shift
exec python3 "$(dirname "$0")/run_apple_build.py" --publish "$IMAGE" --platform "${PLATFORMS:-linux/arm64}" --memory "${APPLE_BUILDER_MEMORY:-6g}" --file "$BUILD_CONTEXT/$dockerfile" "$@" "$BUILD_CONTEXT"

#!/usr/bin/env bash
set -euo pipefail
source "$(dirname "$0")/0000_ministack.sh"
"$PYTHON" scripts/configure_aws.py functions "http://127.0.0.1:$local_port" "$DEV_SELECTION"

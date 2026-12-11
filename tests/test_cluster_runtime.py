"""Exercise Apple image archive cleanup without a running cluster."""

import os
import subprocess
import tempfile
import unittest
from pathlib import Path

SCRIPT = Path(__file__).resolve().parents[1] / "scripts/cluster_runtime.sh"

IMPORT_IMAGE = r"""
set -euo pipefail
source "$1"
container() {
  printf '%s\n' "$*" >>"$CALLS"
  case "$*" in
    "image save "*) return "${SAVE_STATUS:-0}" ;;
    "exec node-a mktemp "*) echo /var/tmp/staged ;;
    "cp "*) return 0 ;;
    "exec node-a ctr "*) return "${IMPORT_STATUS:-0}" ;;
    "exec node-a rm "*) return "${REMOVE_STATUS:-0}" ;;
    "exec node-a sync -f /") return "${SYNC_STATUS:-0}" ;;
    "clean node-a") return "${CLEAN_STATUS:-0}" ;;
    *) echo "Unexpected command: $*" >&2; return 99 ;;
  esac
}
import_apple_image node-a linux/arm64 example:test ""
"""


class ClusterRuntimeTest(unittest.TestCase):
    def test_reclaims_staged_archives_and_preserves_import_status(self):
        import_image = "exec node-a ctr --namespace=k8s.io images import /var/tmp/staged/image.tar"
        remove = "exec node-a rm -rf -- /var/tmp/staged"
        reclaimed = [import_image, remove, "exec node-a sync -f /", "clean node-a"]
        cases = (
            ("success", {}, 0, reclaimed),
            ("import fails", {"IMPORT_STATUS": "26"}, 26, reclaimed),
            ("sync fails", {"SYNC_STATUS": "30"}, 0, reclaimed),
            ("trim fails", {"CLEAN_STATUS": "31"}, 0, reclaimed),
            ("archive removal fails", {"REMOVE_STATUS": "32"}, 0, [import_image, remove]),
            ("save fails before staging", {"SAVE_STATUS": "33"}, 33, []),
        )
        for name, failure, status, expected_calls in cases:
            with self.subTest(name=name), tempfile.TemporaryDirectory() as tmp:
                calls = Path(tmp) / "calls"
                result = subprocess.run(
                    ["bash", "-c", IMPORT_IMAGE, "test", str(SCRIPT)],
                    env={
                        **os.environ,
                        "TMPDIR": tmp,
                        "CALLS": str(calls),
                        "BOTHY_CLUSTER": "apple",
                        "BOTHY_IMAGE_BACKEND": "apple",
                        **failure,
                    },
                    capture_output=True,
                    text=True,
                )
                self.assertEqual(result.returncode, status, result.stderr)
                commands = calls.read_text().splitlines()
                tracked = ("exec node-a ctr ", "exec node-a rm ", "exec node-a sync ", "clean ")
                self.assertEqual([c for c in commands if c.startswith(tracked)], expected_calls)
                if "SYNC_STATUS" in failure:
                    self.assertIn("Could not flush the filesystem on node-a", result.stderr)
                if "CLEAN_STATUS" in failure:
                    self.assertIn("Could not reclaim unused disk space on node-a", result.stderr)

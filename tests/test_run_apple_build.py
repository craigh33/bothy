import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest


SCRIPT = Path(__file__).resolve().parents[1] / "scripts/run_apple_build.py"


class AppleBuildTest(unittest.TestCase):
    def test_bounds_cache_before_stopping_even_after_failed_build(self):
        for build, prune, expected in [(0, 0, 0), (23, 0, 23), (0, 31, 31), (23, 31, 23)]:
            with self.subTest(build=build, prune=prune), tempfile.TemporaryDirectory() as tmp:
                cli = Path(tmp) / "container"
                cli.write_text(
                    '#!/bin/sh\necho "$*" >> "$CALLS"\n'
                    'case "$1" in build) exit "$BUILD";; exec) exit "$PRUNE";; esac\n'
                )
                cli.chmod(0o755)
                calls = Path(tmp) / "calls"
                result = subprocess.run(
                    [sys.executable, SCRIPT, "--tag", "test", "."],
                    env={**os.environ, "PATH": f"{tmp}:{os.environ['PATH']}",
                         "CALLS": str(calls), "BUILD": str(build), "PRUNE": str(prune)},
                    capture_output=True,
                )
                self.assertEqual(calls.read_text().splitlines(), [
                    "build --tag test .",
                    "exec buildkit buildctl prune --all --keep-storage 20000",
                    "clean buildkit",
                    "builder stop",
                ])
                self.assertEqual(result.returncode, expected)

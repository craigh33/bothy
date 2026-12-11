"""Exercise storage configuration on fresh and previously configured Apple nodes."""

import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest

SCRIPTS = Path(__file__).resolve().parents[1] / "scripts"


class ClusterLifecycleTest(unittest.TestCase):
    def test_reclaims_on_each_start_and_removes_the_timer_once(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            scripts = root / "scripts"
            scripts.mkdir()
            for name in ("cluster_lifecycle.sh", "cluster_runtime.sh"):
                shutil.copyfile(SCRIPTS / name, scripts / name)
            guest = (SCRIPTS / "configure_apple_storage.sh").read_text()
            (scripts / "configure_apple_storage.sh").write_text(
                guest.replace("/etc/systemd/system", '"$NODE_DIR"')
                .replace("/var/lib/kubelet/config.yaml", '"$NODE_DIR/config.yaml"')
            )
            timer, service = "bothy-trim.timer", "bothy-trim.service"
            for node in ("existing", "fresh"):
                (root / node).mkdir()
                (root / node / "config.yaml").touch()
            (root / "existing" / "config.yaml").write_text("imageMaximumGCAge: 24h\n")
            (root / "existing" / timer).touch()
            (root / "existing" / service).touch()

            commands = {
                "kubectl": """case "$*" in
                  'config view -o json') echo '{"contexts":[{"name":"bothy","context":{"cluster":"bothy"}}]}' ;;
                  '--context bothy get nodes '*) printf 'existing\nfresh\n' ;;
                  *) exit 99 ;;
                esac""",
                "container": """case "$*" in
                  'exec -i '*) NODE_DIR="$FIXTURE/$3" sh -eu ;;
                  'exec '*" sync -f /") echo "$*" >> "$CALLS" ;;
                  'clean '*) echo "clean $2" >> "$CALLS"; [ "$2" != existing ] ;;
                  *) exit 99 ;;
                esac""",
                "systemctl": 'echo "${NODE_DIR##*/} $*" >> "$CALLS"',
                "findmnt": 'echo "rw,relatime"',
            }
            for name, script in commands.items():
                binary = root / name
                binary.write_text("#!/bin/sh\n" + script + "\n")
                binary.chmod(0o755)
            calls = root / "calls"
            env = {
                **os.environ, "PATH": f"{root}:{os.environ['PATH']}",
                "CALLS": str(calls), "FIXTURE": str(root), "SELECTED_CLUSTER_NAME": "bothy",
            }
            lifecycle = ["bash", str(scripts / "cluster_lifecycle.sh"), "reclamation"]
            for backend in ("apple", "apple", "kind"):
                result = subprocess.run(
                    lifecycle, env={**env, "BOTHY_CLUSTER": backend},
                    capture_output=True, text=True, timeout=10,
                )
                self.assertEqual(result.returncode, 0, result.stderr)
                if backend == "apple":
                    self.assertIn("Could not reclaim unused disk space on existing", result.stderr)
            self.assertEqual(calls.read_text().splitlines(), [
                f"existing disable --now {timer}", f"existing stop {service}",
                "existing daemon-reload", "exec existing sync -f /", "clean existing",
                "fresh restart kubelet", "exec fresh sync -f /", "clean fresh",
                "exec existing sync -f /", "clean existing", "exec fresh sync -f /", "clean fresh",
            ])
            for node in ("existing", "fresh"):
                self.assertFalse((root / node / timer).exists())
                self.assertFalse((root / node / service).exists())
                self.assertEqual((root / node / "config.yaml").read_text().strip(), "imageMaximumGCAge: 24h")

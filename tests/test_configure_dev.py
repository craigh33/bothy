import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

import yaml

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / "scripts"))
import configure_dev as dev


class DevConfigTest(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.out = Path(temp.name) / "output"
        self.enterContext(patch.object(dev, "OUT", self.out))
        self.enterContext(patch.dict(os.environ, {"K8S_NAMESPACE": "workshop",
                                                  "EXPECTED_K8S_CONTEXT": "kind-workshop"}))

    def test_example_runs_standalone_and_ignores_disabled_builds(self):
        config = yaml.safe_load((ROOT / "dev.yaml.example").read_text())
        config["projects"]["site"]["context"] = "does-not-exist"
        dev.configure(config)
        selection = json.loads((self.out / "selection.json").read_text())
        self.assertEqual((selection["build"], selection["addons"], selection["stages"]), ([], [], []))
        rendered = subprocess.check_output(["kubectl", "kustomize", self.out], text=True)
        service, web = yaml.safe_load_all(rendered)
        self.assertEqual(service["metadata"]["namespace"], "workshop")
        self.assertEqual(web["spec"]["template"]["spec"]["containers"][0]["image"], "nginx:stable-alpine")

    def test_pins_digests_registry_ports_and_job_selection(self):
        digest = "sha256:" + "1" * 64
        settings = {"projects": {"web": {"deploy": True, "image": f"localhost:5099/test@{digest}"}},
                    "jobs": {"migrate": {"when": ["unused"], "image": "busybox"},
                             "seed": {"when": ["web"], "image": "busybox", "tag": "1.37"}}}
        dev.configure(settings)
        config = yaml.safe_load((self.out / "apps/web/kustomization.yaml").read_text())
        self.assertEqual(config["images"], [{"name": "web", "newName": "localhost:5099/test", "digest": digest}])
        selection = json.loads((self.out / "selection.json").read_text())
        self.assertEqual(selection["stages"], ["job-seed"])

    def test_runtime_image_loader_is_absent_from_offline_render(self):
        config = yaml.safe_load((ROOT / "examples/stack.yaml").read_text())
        with patch.dict(os.environ, {"BOTHY_CLUSTER": "apple", "BOTHY_IMAGE_BACKEND": "apple",
                                     "BOTHY_LOCAL_REGISTRY": "127.0.0.1:5526"}):
            for runtime in (False, True):
                dev.configure(config, runtime=runtime)
                _, app = yaml.safe_load_all((self.out / "skaffold.yaml").read_text())
                self.assertEqual("hooks" in app["manifests"], runtime)
                self.assertIn("custom", app["build"]["artifacts"][0])

    def test_addon_overrides_and_dependencies(self):
        dev.configure({"projects": {"web": {"deploy": True, "image": "nginx"}},
                       "flags": {"welcome": True}, "addons": {"postgres": {"ports": []}}})
        selection = json.loads((self.out / "selection.json").read_text())
        self.assertEqual(selection["addons"], ["postgres", "unleash"])
        app = yaml.safe_load((self.out / "skaffold.yaml").read_text())
        self.assertEqual([p["localPort"] for p in app["portForward"]], [4242])

    def test_duplicate_ports_fail_early(self):
        config = {"projects": {"web": {"deploy": True, "image": "nginx",
                                       "ports": [{"port": 80, "localPort": 5432}]}}, "addons": ["postgres"]}
        with self.assertRaisesRegex(ValueError, "duplicate localPort"):
            dev.configure(config)

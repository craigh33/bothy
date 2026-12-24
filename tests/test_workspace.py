import argparse
import os
from pathlib import Path
import socket
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

import yaml

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / "scripts"))
import configure_dev
import workspace


class WorkspaceTest(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name).resolve()
        self.config = self.root / "shop/bothy.yaml"
        self.config.parent.mkdir()
        self.config.write_text("""
name: shop
projects:
  api: {context: ../api, image: example/api, port: 8080}
  worker: {image: example/worker}
  web: {image: example/web, deploy: false}
profiles: {quick: [api], full: ['*']}
addons: {postgres: {databases: [orders]}}
""")
        self.args = argparse.Namespace(action="render", runtime="kind", cluster=None,
                                       profile=None, services=[], published=False)
        self.enterContext(patch.object(workspace, "STATE", self.root / "stacks"))
        self.enterContext(patch.object(workspace, "yaml", yaml, create=True))
        self.enterContext(patch.object(workspace, "engine", configure_dev, create=True))
        self.enterContext(patch.object(configure_dev, "OUT", self.root / "output"))
        self.enterContext(patch.dict(os.environ))

    def test_published_without_checkout(self):
        self.args.published = True
        _, settings = workspace.resolve(self.config, self.args, {})
        configure_dev.configure(settings)
        self.assertFalse(settings["projects"]["web"]["deploy"])
        self.assertFalse(settings["projects"]["api"]["build"])
        self.assertEqual(settings["databases"], ["orders"])

    def test_local_override_and_profile(self):
        self.config.with_suffix(".local.yaml").write_text("projects: {api: {port: 9080}}")
        self.args.services = ["api"]
        self.args.profile = "quick"
        _, settings = workspace.resolve(self.config, self.args, {"api": "published"})
        api = settings["projects"]["api"]
        self.assertTrue(api["build"])
        self.assertEqual(api["context"], str(self.root / "api"))
        self.assertEqual(api["ports"], [{"port": 9080, "localPort": 9080}])
        self.assertFalse(settings["projects"]["worker"]["deploy"])
        with self.assertRaisesRegex(ValueError, "build context"):
            configure_dev.configure(settings)

    def test_sibling_detection(self):
        self.args.services = ["worker"]
        with self.assertRaisesRegex(ValueError, "set context"):
            workspace.resolve(self.config, self.args, {})
        directory = self.root / "worker"
        directory.mkdir()
        (directory / "Dockerfile").write_text("FROM scratch\n")
        _, settings = workspace.resolve(self.config, self.args, {})
        self.assertEqual(settings["projects"]["worker"]["context"], str(directory))
        self.assertFalse(settings["projects"]["api"]["build"])

    def test_unknown_selections(self):
        self.args.profile = "missing"
        with self.assertRaisesRegex(ValueError, "unknown profile"):
            workspace.resolve(self.config, self.args, {})
        self.args.profile = "full"
        self.args.services = ["missing"]
        with self.assertRaisesRegex(ValueError, "unknown services"):
            workspace.resolve(self.config, self.args, {})

    def test_distinct_checkouts_and_ports(self):
        one = workspace.Workspace(self.config, self.args)
        two = workspace.Workspace(self.root / "worktree/bothy.yaml", self.args)
        self.assertNotEqual(one.namespace, two.namespace)
        self.assertEqual(one.cluster, two.cluster)
        with socket.socket() as used:
            used.bind(("127.0.0.1", 0))
            occupied = used.getsockname()[1]
            first = one.allocate("api", 80, occupied)
            second = one.allocate("site", 80, occupied)
            self.assertEqual(len({occupied, first, second}), 3)
            one.state.update(ports=one.ports)
            one.save()
            restarted = workspace.Workspace(self.config, self.args)
            self.assertEqual(restarted.allocate("api", 80, occupied), first)

    def test_ownership_labels(self):
        stack = workspace.Workspace(self.config, self.args)
        _, settings = workspace.resolve(self.config, self.args, {})
        settings["addons"] = ["lgtm", "ministack"]
        configure_dev.configure(settings, owner=stack.key)
        for path in ("apps/api", "addons/postgres", "addons/lgtm"):
            resources = list(yaml.safe_load_all(subprocess.check_output(
                    ["kubectl", "kustomize", str(configure_dev.OUT / path)], text=True)))
            for resource in resources:
                meta = resource["metadata"]
                self.assertEqual(meta["labels"]["bothy.dev/workspace"], stack.key)
                if resource["kind"] == "ClusterRoleBinding":
                    self.assertEqual(meta["name"], "bothy-vector-" + stack.key)

    def test_refuse_unowned_namespace(self):
        stack = workspace.Workspace(self.config, self.args)
        stack.state.update(namespace=stack.namespace)
        self.args.action = "down"
        with patch("subprocess.check_output", return_value="different"), patch("subprocess.run") as run:
            with self.assertRaisesRegex(ValueError, "unowned"):
                stack.operate(self.args)
            run.assert_not_called()

    def test_custom_addon(self):
        self.config.with_name("mail.yaml").write_text("""
image: axllent/mailpit:v1.27.0
ports: [{port: 1025}, {port: 8025, localPort: 8025}]
""")
        self.config.with_suffix(".local.yaml").write_text("addons: {mail: {file: mail.yaml}}")
        stack = workspace.Workspace(self.config, self.args)
        _, settings = workspace.resolve(self.config, self.args, {})
        configure_dev.configure(settings, owner=stack.key)
        target = configure_dev.OUT / "addons/mail"
        resources = list(yaml.safe_load_all(subprocess.check_output(["kubectl", "kustomize", target], text=True)))
        service, deployment = resources
        self.assertEqual(len(service["spec"]["ports"]), 2)
        container = deployment["spec"]["template"]["spec"]["containers"][0]
        self.assertEqual(container["image"], "axllent/mailpit:v1.27.0")
        self.assertEqual(deployment["metadata"]["labels"]["bothy.dev/workspace"], stack.key)
        config = yaml.safe_load((configure_dev.OUT / "skaffold.yaml").read_text())
        self.assertIn(8025, [p["localPort"] for p in config["portForward"]])

    def test_custom_addon_names(self):
        _, settings = workspace.resolve(self.config, self.args, {})
        for key in ("api", "bad/name", "../bad"):
            settings["addons"] = {key: {"image": "nginx"}}
            with self.subTest(key=key), self.assertRaisesRegex(ValueError, "conflicting add-on"):
                configure_dev.configure(settings, owner="example")

    def test_restore_requires_confirmation_and_archive(self):
        stack = workspace.Workspace(self.config, self.args)
        stack.state.update(namespace=stack.namespace)
        self.args.action = "db"
        self.args.operation = "restore"
        self.args.database = "demo"
        self.args.input = self.root / "snapshot.pgc"
        self.args.input.write_text("plain text")
        self.args.replace = False
        with patch("subprocess.run") as run:
            with self.assertRaisesRegex(ValueError, "--replace"):
                stack.operate(self.args)
            self.args.replace = True
            with self.assertRaisesRegex(ValueError, "custom-format"):
                stack.operate(self.args)
            run.assert_not_called()

    def test_discover_uses_local_overrides(self):
        self.config.with_suffix(".local.yaml").write_text("projects: {api: {context: ./checkout}}")
        directory = self.config.parent / "checkout"
        directory.mkdir()
        (directory / "Dockerfile").write_text("FROM scratch\n")
        self.args.file = self.config
        self.args.action = "discover"
        with patch("builtins.print") as output:
            workspace.run(self.args)
        self.assertIn("found", output.call_args_list[0].args[0])
        self.assertIn(str(directory), output.call_args_list[0].args[0])

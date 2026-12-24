import os
from pathlib import Path
import sys
import tempfile
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "scripts"))
from compose import projects_from_compose


class ComposeTest(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.file = Path(tmp.name) / "compose.yaml"

    def test_build_image_ports_and_worker(self):
        self.file.write_text("""
services:
  api:
    build: {context: ./server, dockerfile: Dockerfile.dev}
    image: example/api:1
    ports: ["127.0.0.1:8080:80/tcp", 9090]
    environment: {LOG_LEVEL: info}
  worker:
    image: busybox
    entrypoint: ["/bin/sh"]
    command: ["-c", "echo hello"]
""")
        stack = projects_from_compose(self.file)
        self.assertEqual(stack["api"]["context"], os.path.relpath(self.file.parent / "server"))
        self.assertTrue(stack["api"]["build"])
        self.assertEqual(stack["api"]["image"], "example/api:1")
        self.assertEqual(stack["api"]["ports"], [{"port": 80, "localPort": 8080}, {"port": 9090, "localPort": 9090}])
        self.assertEqual(stack["worker"]["container"], {"command": ["/bin/sh"], "args": ["-c", "echo hello"]})

    def test_reject_unsupported_settings(self):
        for spec in ("volumes: [data:/data]", "ports: ['99999:80']", "ports: ['53:53/udp']",
                     "environment: ['NAME']", "image: example/$TAG", "build: https://example.com",
                     "depends_on: [db]", "command: sleep 10"):
            with self.subTest(spec=spec), self.assertRaises(ValueError):
                self.file.write_text("services:\n  app:\n    image: busybox\n    " + spec + "\n")
                projects_from_compose(self.file)

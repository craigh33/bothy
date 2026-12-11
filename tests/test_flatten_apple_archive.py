"""Check the platform manifest is correctly named for a containerd import."""

import io
import json
import subprocess
import sys
import tarfile
import tempfile
import unittest
from pathlib import Path

SCRIPT = Path(__file__).resolve().parents[1] / "scripts/flatten_apple_archive.py"


class FlattenAppleArchiveTest(unittest.TestCase):
    def test_names_amd64_manifest_without_moving_image_layers(self):
        name = "registry.example/web:pre"
        manifest_digest = "sha256:" + "a" * 64
        index_digest = "sha256:" + "b" * 64
        manifest_path = "blobs/" + manifest_digest.replace(":", "/", 1)
        index_path = "blobs/" + index_digest.replace(":", "/", 1)
        manifest = {
            "digest": manifest_digest,
            "mediaType": "application/vnd.oci.image.manifest.v1+json",
            "platform": {"os": "linux", "architecture": "amd64"},
            "size": 42,
        }
        named = {
            "digest": index_digest,
            "mediaType": "application/vnd.oci.image.index.v1+json",
            "size": 80,
            "annotations": {
                "io.containerd.image.name": name,
                "org.opencontainers.image.ref.name": name,
            },
        }
        index = {"schemaVersion": 2, "manifests": [named]}
        platform_index = {
            "manifests": [
                {
                    **manifest,
                    "digest": "sha256:" + "c" * 64,
                    "platform": {"os": "linux", "architecture": "arm64"},
                },
                manifest,
            ]
        }

        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp) / "image.tar"
            files = {
                "index.json": json.dumps(index).encode(),
                index_path: json.dumps(platform_index).encode(),
                manifest_path: b"AMD64 manifest",
            }
            with tarfile.open(path, "w") as archive:
                for filename, contents in files.items():
                    member = tarfile.TarInfo(filename)
                    member.size = len(contents)
                    archive.addfile(member, io.BytesIO(contents))
            original_size = path.stat().st_size

            result = subprocess.run(
                [sys.executable, str(SCRIPT), str(path), manifest_digest],
                capture_output=True,
                text=True,
            )
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertEqual(path.stat().st_size, original_size)
            with tarfile.open(path, "r:") as archive:
                resolved = json.load(archive.extractfile("index.json"))["manifests"]
                self.assertEqual(
                    resolved,
                    [
                        {
                            "digest": manifest_digest,
                            "mediaType": manifest["mediaType"],
                            "size": manifest["size"],
                            "annotations": {"io.containerd.image.name": name},
                        }
                    ],
                )
                for filename in (index_path, manifest_path):
                    self.assertEqual(
                        archive.extractfile(filename).read(), files[filename]
                    )

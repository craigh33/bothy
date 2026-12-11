from pathlib import Path
import sys
import tempfile
import unittest
from zipfile import ZipFile

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "scripts"))
from fetch_lambda_artifacts import version_for


class LambdaArtifactTest(unittest.TestCase):
    def test_content_pinning_and_architecture_validation(self):
        with tempfile.TemporaryDirectory() as tmp:
            archive = Path(tmp) / "function.zip"
            with ZipFile(archive, "w") as file:
                file.writestr("bootstrap", b"\x7fELF" + bytes(14) + b"\xb7\0")
            self.assertEqual(version_for(archive), version_for(archive, "arm64"))
            with self.assertRaisesRegex(ValueError, "x86_64"):
                version_for(archive, "x86_64")
            with ZipFile(archive, "a") as file:
                before = version_for(archive)
                file.writestr("data", b"changed code")
            self.assertNotEqual(before, version_for(archive))

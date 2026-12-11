"""Resolve the image or ZIP version for one generated project."""
import argparse
from pathlib import Path
import os
import tempfile

import yaml


def resolve(directory, digest=None, version=None):
    path = directory / "kustomization.yaml"
    config = yaml.safe_load(path.read_text())
    if digest:
        image, = config["images"]
        image.pop("newTag", None)
        image["digest"] = digest
    if version:
        generator, = config["configMapGenerator"]
        generator["literals"] = [f"version={version}"]
    with tempfile.NamedTemporaryFile(mode="w", dir=directory, delete=False) as temp:
        yaml.safe_dump(config, temp, sort_keys=False)
    os.replace(temp.name, path)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("directory", type=Path)
    parser.add_argument("--digest", required=True)
    args = parser.parse_args()
    resolve(args.directory, digest=args.digest)

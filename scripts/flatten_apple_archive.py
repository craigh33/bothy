#!/usr/bin/env python3
"""Expose the chosen AMD64 manifest directly in an Apple Container OCI archive."""

import argparse
import json
import tarfile
from pathlib import Path


def flatten_archive(path: Path, digest: str) -> None:
    """Keep the name and blobs while replacing the named platform index."""
    with tarfile.open(path, "r:") as archive:
        member = archive.getmember("index.json")
        with archive.extractfile(member) as index_file:
            index = json.load(index_file)
        named, = index["manifests"]
        if named["digest"] == digest:
            return

        blob_path = "blobs/" + named["digest"].replace(":", "/", 1)
        with archive.extractfile(blob_path) as platform_index:
            manifests = json.load(platform_index)["manifests"]
        manifest = next((entry for entry in manifests if entry["digest"] == digest), None)
        if manifest is None:
            raise ValueError(f"archive does not contain manifest {digest}")

        index["manifests"] = [
            {
                "mediaType": manifest["mediaType"],
                "digest": digest,
                "size": manifest["size"],
                "annotations": {
                    "io.containerd.image.name": named["annotations"]["io.containerd.image.name"]
                },
            }
        ]

    # Keep the tar header and layer offsets so no large layer has to be copied.
    replacement = json.dumps(index, separators=(",", ":")).encode()
    if len(replacement) > member.size:
        raise ValueError("replacement OCI index does not fit in the archive")
    with path.open("r+b") as file:
        file.seek(member.offset_data)
        file.write(replacement.ljust(member.size))


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("archive", type=Path)
    parser.add_argument("digest")
    args = parser.parse_args()
    flatten_archive(args.archive, args.digest)

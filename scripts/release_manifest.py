"""Record the tested source tree for a candidate or promote its release manifest."""
import argparse
import json
import os
from pathlib import Path
import re
import subprocess


TAG = re.compile(r"v(?:0|[1-9]\d*)(?:\.(?:0|[1-9]\d*)){2}(?:-pre\.(?:0|[1-9]\d*))?\Z")


def manifest(tag, sha, tree, repository, run_url, candidate=None):
    if not TAG.fullmatch(tag) or tag == "v0.0.0":
        raise ValueError(f"Unsupported release tag {tag}")
    source = {"repository": repository, "sha": sha, "tree": tree}
    if "-pre." in tag:
        return {"source": source, "candidate": {"tag": tag, "run": run_url}}
    if not candidate:
        raise ValueError("Publish a candidate from the tested tree before its stable release")
    name = candidate["candidate"]["tag"]
    if (not TAG.fullmatch(name) or not name.startswith(tag + "-pre.")
            or candidate["source"]["tree"] != tree or candidate["source"]["repository"] != repository):
        raise ValueError("Candidate version, repository or source tree differs from the stable release")
    return {**candidate, "release": {"tag": tag, "sha": sha, "run": run_url}}


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("output", type=Path)
    parser.add_argument("--candidate", type=Path)
    args = parser.parse_args()
    tree = subprocess.check_output(["git", "rev-parse", "HEAD^{tree}"], text=True).strip()
    repo = os.environ["GITHUB_REPOSITORY"]
    run = f"{os.environ['GITHUB_SERVER_URL']}/{repo}/actions/runs/{os.environ['GITHUB_RUN_ID']}"
    previous = json.loads(args.candidate.read_text()) if args.candidate else None
    data = manifest(os.environ["GITHUB_REF_NAME"], os.environ["GITHUB_SHA"], tree, repo, run, previous)
    args.output.write_text(json.dumps(data, indent=2) + "\n")

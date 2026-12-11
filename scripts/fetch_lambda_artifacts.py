"""Stage selected Lambda ZIPs in the local emulator, keyed by content digest."""
import fnmatch
import hashlib
import json
from pathlib import Path
import subprocess
import sys
import tempfile
from urllib.parse import quote, urlsplit
import zipfile

from resolve_overlay import resolve


def output(*args):
    return subprocess.check_output(args, text=True)


def download(spec, path):
    pattern = spec.get("asset", "*.zip")
    tag = str(spec.get("tag", "latest"))
    if "path" in spec:
        return Path(spec["path"])
    if "url" in spec:
        subprocess.run(["curl", "--fail", "--location", "--proto", "=https", "--proto-redir", "=https",
                        "--silent", "--show-error", "--output", path, spec["url"]], check=True)
        return path
    if "github" in spec:
        repo = spec["github"]
        if tag == "pre":
            releases = json.loads(output("gh", "api", "--paginate", "--slurp",
                                         f"repos/{repo}/releases?per_page=100"))
            tag = next(r["tag_name"] for page in releases for r in page if r["prerelease"] and not r["draft"])
        args = ["gh", "release", "download"]
        if tag != "latest":
            args.append(tag)
        subprocess.run([*args, "--repo", repo, "--pattern", pattern, "--output", path], check=True)
        return path
    project = quote(str(spec["gitlab"]), safe="")
    host = spec.get("host", "gitlab.com")
    api = ["glab", "api", "--hostname", host]
    if tag in ("latest", "pre"):
        pages = output(*api, "--paginate", f"projects/{project}/releases?per_page=100")
        decoder = json.JSONDecoder()
        releases = []
        while pages.strip():
            page, end = decoder.raw_decode(pages.lstrip())
            releases.extend(page)
            pages = pages.lstrip()[end:]
    else:
        releases = [json.loads(output(*api, f"projects/{project}/releases/{quote(tag, safe='')}"))]
    for release in releases:
        if tag in ("pre", "latest") and (("-" in release["tag_name"]) != (tag == "pre")):
            continue
        for link in release["assets"]["links"]:
            if fnmatch.fnmatchcase(link["name"], pattern):
                url = urlsplit(link["url"])
                if url.scheme != "https" or url.netloc != host or not url.path.startswith("/api/v4/"):
                    raise ValueError("GitLab asset must be on the configured GitLab API host")
                with path.open("wb") as file:
                    subprocess.run([*api, url.path[8:]], stdout=file, check=True)
                return path
    if tag in ("pre", "latest") and "jobArtifact" in spec:
        ref = quote(spec.get("ref", "main"), safe="")
        asset = quote(spec["jobArtifact"])
        job = quote(spec.get("job", "build"), safe="")
        with path.open("wb") as file:
            subprocess.run([*api, f"projects/{project}/jobs/artifacts/{ref}/raw/{asset}?job={job}"],
                           stdout=file, check=True)
        return path
    raise ValueError("No matching release ZIP")


def version_for(archive, architecture=None):
    with zipfile.ZipFile(archive) as package:
        if package.testzip() is not None:
            raise ValueError("Corrupt ZIP")
        with package.open("bootstrap") as bootstrap:
            header = bootstrap.read(20)
        if architecture:
            machine = {"arm64": 183, "x86_64": 62}[architecture]
            if header[:4] != b"\x7fELF" or int.from_bytes(header[18:20], "little") != machine:
                raise ValueError(f"Expected a {architecture} ELF bootstrap")
    with archive.open("rb") as stream:
        digest = hashlib.sha256()
        for block in iter(lambda: stream.read(1 << 20), b""):
            digest.update(block)
        return digest.hexdigest()


def stage(selection, endpoint):
    for name, function in json.loads(selection.read_text())["functions"].items():
        if "artifact" not in function:
            continue
        with tempfile.TemporaryDirectory() as tmp:
            archive = download(function["artifact"], Path(tmp) / "function.zip")
            version = version_for(archive, function.get("architecture"))
            bucket = function.get("bucket", "bothy-lambda-artifacts")
            subprocess.run(["aws", "--endpoint-url", endpoint, "s3", "cp", archive,
                            f"s3://{bucket}/{name}/{version}.zip", "--only-show-errors"], check=True)
            resolve(selection.parent / "apps" / name, version=version)


if __name__ == "__main__":
    stage(Path(sys.argv[1]), sys.argv[2])

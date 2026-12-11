"""Report the selected cluster's disk usage without starting containers or changing state."""

from datetime import datetime, timezone
import json
import os
from pathlib import Path
import re
import shutil
import subprocess


GB = 1_000_000_000
BUDGET = 60 * GB
PG_MOUNT = "/var/lib/postgresql/data"


def output(*command):
    try:
        return subprocess.run(
            command, capture_output=True, text=True, check=True, timeout=30
        ).stdout.strip()
    except (OSError, subprocess.SubprocessError):
        return None


def json_output(*command):
    try:
        return json.loads(output(*command) or "null")
    except ValueError:
        return None


def allocated_bytes(path):
    # du -k counts allocated 1 KiB blocks, including the VM's sparse root disk.
    result = output("du", "-sk", str(path))
    if result:
        blocks = result.split()[0]
        if blocks.isdecimal():
            return int(blocks) * 1024
    return None


def size(value):
    return "unavailable" if value is None else f"{value / GB:.2f} GB"


def apple_disks(cluster):
    status = json_output("container", "system", "status", "--format", "json") or {}
    app_root = (status.get("paths") or {}).get("appRoot")
    root = Path(app_root) if isinstance(app_root, str) and Path(app_root).is_absolute() else None
    clusters = json_output("container", "cluster", "list", "--nodes", "--format", "json") or []
    descriptors = []
    for entry in clusters:
        if isinstance(entry, dict) and entry.get("id") == cluster:
            descriptors = (entry.get("configuration") or {}).get("nodes") or []
            break
    nodes = [node["name"] for node in descriptors if isinstance(node, dict) and node.get("name")]

    print("Apple Container host allocations")
    tracked = []
    if not nodes or len(nodes) != len(descriptors):
        print("  Selected nodes: unavailable" if not nodes else "  Unidentified node: unavailable")
        tracked.append(None)
    components = [(f"Node {node}", node) for node in nodes]
    components.extend([("Build registry", "bothy-dev-registry"), ("Native builder", "buildkit")])
    for label, name in components:
        amount = allocated_bytes(root / "containers" / name) if root is not None else None
        print(f"  {label}: {size(amount)}")
        tracked.append(amount)

    cache = Path.home() / "Library/Caches/Bothy/registry"
    cache_bytes = (allocated_bytes(cache) if cache.is_dir() else 0) if root else None
    print(f"  Registry cache: {size(cache_bytes)}")
    tracked.append(cache_bytes)
    total = sum(amount for amount in tracked if amount is not None)
    if all(amount is None for amount in tracked[:-1]) and not cache_bytes:
        print("Tracked allocation: unavailable")
    elif None in tracked:
        print(f"Tracked allocation: unavailable (measured {size(total)} across available components)")
    else:
        print(f"Tracked allocation: {size(total)}")
    if total >= BUDGET:
        print("WARNING: Measured allocation has reached the 60 GB local budget.")
    elif None in tracked:
        print("60 GB budget check: incomplete")
    else:
        print("60 GB budget check: below threshold")

    print("Shared Apple image storage (outside the budget)")
    for label, folder in (("Image blobs", "content/blobs"), ("Image snapshots", "snapshots")):
        amount = allocated_bytes(root / folder) if root is not None else None
        print(f"  {label}: {size(amount)}")
    return root


def data_device_writes(reading):
    """Match the data volume's mountinfo device to its cgroup v2 byte counter."""
    mounts, separator, io_stats = (reading or "").partition("\nIO_STAT\n")
    if not separator:
        return None
    devices = set()
    for line in mounts.splitlines():
        fields = line.split()
        if len(fields) >= 6 and fields[4] == PG_MOUNT:
            devices.add(fields[2])
    if len(devices) != 1:
        return None
    device = devices.pop()
    for line in io_stats.splitlines():
        fields = line.split()
        if fields and fields[0] == device:
            for field in fields[1:]:
                if re.fullmatch(r"wbytes=[0-9]+", field):
                    return device, int(field.split("=")[1])
    return None


def postgres_identity(pod):
    if not pod or not pod.get("metadata", {}).get("uid"):
        return None
    for container in pod.get("status", {}).get("containerStatuses", []):
        if (
            container["name"] == "postgres"
            and "running" in container.get("state", {})
            and container.get("containerID")
        ):
            return pod["metadata"]["uid"], container["containerID"]
    return None


def postgres_writes(cluster, context, backend, namespace):
    print(f"PostgreSQL data-device writes ({context}, {namespace})")
    kube = ["kubectl", "--context", context, "--request-timeout=5s"]
    owner = output(*kube, "config", "view", "--minify", "-o", "jsonpath={.contexts[0].context.cluster}")
    if owner != (cluster if backend == "apple" else f"kind-{cluster}"):
        print("  unavailable (could not verify the selected local context)")
        return
    kube.extend(["-n", namespace])
    pods = json_output(*kube, "get", "pods", "-l", "app=postgres",
                       "--field-selector", "status.phase=Running", "-o", "json") or {}
    if not pods.get("items"):
        print("  unavailable (no readable running PostgreSQL pod)")
        return

    for pod in pods["items"]:
        name = pod["metadata"]["name"]
        identity = postgres_identity(pod)
        if identity:
            reading = output(*kube, "exec", name, "-c", "postgres", "--", "sh", "-ec",
                             "cat /proc/self/mountinfo; echo IO_STAT; cat /sys/fs/cgroup/io.stat")
            stamp = datetime.now(timezone.utc).isoformat(timespec="seconds")
            writes = data_device_writes(reading)
            # Do not attach a replacement container's counter to the previous container ID.
            if writes is not None and identity == postgres_identity(
                json_output(*kube, "get", "pod", name, "-o", "json")
            ):
                device, count = writes
                uid, container_id = identity
                print(f"  {name}: {count} bytes ({size(count)}) written to device {device} at {stamp}")
                print(f"    Pod UID {uid}, container {container_id}")
                continue
        print(f"  {name}: unavailable (container changed or data-device counter unreadable)")


def main():
    cluster = os.environ["SELECTED_CLUSTER_NAME"]
    backend = os.environ["BOTHY_CLUSTER"]
    context = os.environ["EXPECTED_K8S_CONTEXT"]
    print(f"Local storage for {cluster} ({backend})")
    root = None
    if backend == "apple":
        root = apple_disks(cluster)
    else:
        print("Per-cluster host allocation and the 60 GB budget check are unavailable for Kind.")
    filesystem = root or Path.home()
    try:
        free = shutil.disk_usage(filesystem).free
    except OSError:
        free = None
    print(f"Host free on {filesystem}: {size(free)}")
    postgres_writes(cluster, context, backend, os.environ.get("K8S_NAMESPACE", "bothy"))


if __name__ == "__main__":
    main()

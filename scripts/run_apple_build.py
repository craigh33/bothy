#!/usr/bin/env python3
"""Run a native Apple build and bound its cache before releasing the VM."""

import fcntl
import os
from pathlib import Path
import signal
import subprocess
import sys


def interrupted(signum, _frame):
    raise SystemExit(128 + signum)


for signum in (signal.SIGHUP, signal.SIGINT, signal.SIGTERM):
    signal.signal(signum, interrupted)
lock_path = Path("/tmp") / f"bothy-apple-builder-{os.getuid()}.lock"
lock_fd = os.open(lock_path, os.O_CREAT | os.O_WRONLY | os.O_NOFOLLOW, 0o600)
args = sys.argv[1:]
publish = args[1] if args[:1] == ["--publish"] else None
if publish:
    args = ["--tag", publish, *args[2:]]
with os.fdopen(lock_fd, "w") as lock:
    fcntl.flock(lock, fcntl.LOCK_EX)
    try:
        build_status = subprocess.run(["container", "build", *args]).returncode
        if publish and build_status == 0:
            try:
                build_status = subprocess.run(["container", "image", "push", "--scheme", "http", publish]).returncode
            finally:
                # Skaffold resolves the published tag in the registry.
                removed = subprocess.run(["container", "image", "delete", publish]).returncode
                build_status = build_status or removed
    finally:
        for signum in (signal.SIGHUP, signal.SIGINT, signal.SIGTERM):
            signal.signal(signum, signal.SIG_IGN)
        prune_status = subprocess.run(
            ["container", "exec", "buildkit", "buildctl", "prune", "--all", "--keep-storage", "20000"],
            stdout=subprocess.DEVNULL,
        ).returncode
        trim_status = subprocess.run(["container", "clean", "buildkit"]).returncode
        stop_status = subprocess.run(["container", "builder", "stop"]).returncode

status = build_status or prune_status or trim_status or stop_status
sys.exit(128 - status if status < 0 else status)

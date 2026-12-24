"""Run Bothy from a project's own checkout."""
import argparse
import fcntl
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import socket
import subprocess
import sys
import tempfile
import time

ROOT = Path(__file__).resolve().parents[1]
HOME = ROOT.parent
STATE = HOME / "stacks"
SLUG = re.compile(r"[a-z][a-z0-9-]{0,38}[a-z0-9]|[a-z]")


def arguments():
    parser = argparse.ArgumentParser(prog="bothy", description="Local Kubernetes development for one or more projects.")
    commands = parser.add_subparsers(dest="action", required=True)
    init = commands.add_parser("init", help="create bothy.yaml from Dockerfiles or an image")
    init.add_argument("--image")
    init.add_argument("--port", type=int)
    init.add_argument("--compose", type=Path, help="import a simple Compose file")
    commands.add_parser("list", help="list workspaces and their last launch settings")
    for action, help_text in [
        ("up", "start the stack and forward ports"), ("dev", "watch local services, e.g. bothy dev api worker"),
        ("render", "print Kubernetes manifests without starting a cluster"),
        ("doctor", "check configuration, tooling and runtime"),
        ("down", "stop workloads, keeping volumes and secrets"), ("status", "show workloads and local ports"),
        ("ui", "inspect services and their logs interactively"),
        ("discover", "locate local build contexts for this project"),
        ("ports", "show local endpoints"), ("logs", "follow service logs"), ("shell", "open a shell in a service"),
        ("restart", "restart a service"), ("db", "connect to, snapshot or restore Postgres"),
        ("use", "select local or published sources for future launches"),
    ]:
        sub = commands.add_parser(action, help=help_text)
        sub.add_argument("-f", "--file", type=Path, help="path to bothy.yaml")
        if action in ("up", "dev", "doctor", "render"):
            sub.add_argument("--runtime", choices=["kind", "apple"])
            sub.add_argument("--cluster", help="use a dedicated Bothy cluster")
            sub.add_argument("--profile")
            sub.add_argument("--published", action="store_true", help="use published images for the selection")
        if action == "dev":
            sub.add_argument("services", nargs="*")
        if action == "use":
            sub.add_argument("source", choices=("published", "local", "default"))
            sub.add_argument("services", nargs="+")
        if action in ("logs", "shell", "restart"):
            sub.add_argument("service")
        if action == "db":
            sub.add_argument("operation", choices=("connect", "snapshot", "restore"))
            sub.add_argument("database", nargs="?", default="postgres")
            sub.add_argument("--output", type=Path)
            sub.add_argument("--input", type=Path)
            sub.add_argument("--replace", action="store_true", help="allow restoring over the selected local database")
    return parser.parse_args()


def bootstrap():
    if sys.version_info < (3, 11):
        sys.exit("Bothy requires Python 3.11 or newer")
    requirements = ROOT / "requirements.txt"
    try:
        import yaml
        if f"PyYAML=={yaml.__version__}" == requirements.read_text().strip():
            return
    except ImportError:
        pass
    key = hashlib.sha256(requirements.read_bytes()).hexdigest()[:10]
    env = HOME / f"python-{sys.implementation.cache_tag}-{key}"
    python = env / "bin/python"
    with (HOME / "install.lock").open("a") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX)
        if not (env / "installed").exists() or not python.exists():
            print("Setting up Bothy’s private Python environment…", file=sys.stderr)
            subprocess.run([sys.executable, "-m", "venv", str(env)], check=True, stdout=sys.stderr)
            subprocess.run([python, "-m", "pip", "install", "--disable-pip-version-check",
                            "-q", "-r", requirements], check=True, stdout=sys.stderr)
            (env / "installed").touch()
    if Path(sys.executable) == python:
        sys.exit(f"Could not load PyYAML in {env}")
    os.execv(python, [str(python), "-E", "-s", "-B", *sys.argv])


def init(args):
    name = re.sub("[^a-z0-9]+", "-", Path.cwd().name.lower()).strip("-")[:40].rstrip("-")
    if not SLUG.fullmatch(name):
        name = "app"
    if args.port is not None and not 1 <= args.port <= 65535:
        raise ValueError("port must be between 1 and 65535")
    projects = {}
    dockerfiles = [Path("Dockerfile")] if Path("Dockerfile").is_file() else sorted(
        path for path in Path.cwd().glob("*/Dockerfile") if path.is_file() and not path.parent.name.startswith("."))
    if args.compose:
        from compose import projects_from_compose
        if args.image or args.port:
            raise ValueError("choose --compose or --image/--port")
        projects = projects_from_compose(args.compose)
        print("Review imported environment values before committing bothy.yaml.")
    elif args.image or not dockerfiles:
        projects["web"] = {"image": args.image or "nginx:stable-alpine", "port": args.port or 80}
    else:
        for dockerfile in dockerfiles:
            directory = dockerfile.parent
            service = "app" if directory == Path(".") else directory.name.lower().replace("_", "-")
            if not SLUG.fullmatch(service) or service in projects:
                raise ValueError(f"cannot infer a unique service name from {directory}")
            ports = re.findall(r"(?im)^\s*EXPOSE\s+(\d+)(?:/tcp)?(?:\s|$)", dockerfile.read_text())
            projects[service] = {"context": os.path.relpath(directory)}
            if args.port or ports:
                projects[service]["port"] = args.port or int(ports[-1])
    with Path("bothy.yaml").open("x") as config:
        yaml.safe_dump({"name": name, "projects": projects}, config, sort_keys=False)
    print("Created bothy.yaml. Review the services, then run bothy up.")


def read_settings(config):
    settings = yaml.safe_load(config.read_text())
    if not isinstance(settings, dict):
        raise ValueError("expected a mapping in " + str(config))
    local = config.with_suffix(".local.yaml")
    if local.exists():
        changes = yaml.safe_load(local.read_text()) or {}
        pending = [(settings, changes)]
        while pending:
            target, patch = pending.pop()
            if not isinstance(patch, dict):
                raise ValueError(f"expected a mapping in {local}")
            for key, value in patch.items():
                if isinstance(value, dict) and isinstance(target.get(key), dict):
                    pending.append((target[key], value))
                else:
                    target[key] = value
    return settings


def resolve(config, args, overrides):
    settings = read_settings(config)
    name = settings.pop("name", "bothy")
    if not isinstance(name, str) or not SLUG.fullmatch(name):
        raise ValueError("name must be a short lowercase DNS label (up to 40 characters)")
    projects = settings.get("projects")
    if not isinstance(projects, dict) or not projects:
        raise ValueError("add at least one service under projects")
    profiles = settings.pop("profiles", {})
    if not isinstance(profiles, dict):
        raise ValueError("profiles must map names to lists of services")
    requested = getattr(args, "services", [])
    if args.profile and args.profile not in profiles:
        raise ValueError(f"unknown profile {args.profile}. Choose from {', '.join(profiles)}")
    if args.published and requested:
        raise ValueError("choose local services or --published")
    for profile, members in profiles.items():
        if not isinstance(members, list) or not members or (members != ["*"] and any(s not in projects for s in members)):
            raise ValueError(f"invalid service list for profile {profile}")
    unknown = set(requested) - projects.keys()
    if unknown:
        raise ValueError("unknown services: " + ", ".join(sorted(unknown)))
    chosen = profiles.get(args.profile)
    for key, project in projects.items():
        if not isinstance(project, dict):
            raise ValueError(f"{key}: expected service settings")
        if chosen is not None:
            project["deploy"] = chosen == ["*"] or key in chosen
        else:
            project.setdefault("deploy", True)
        if key in requested:
            project["deploy"] = True
        source = overrides.get(key)
        if requested:
            source = "local" if key in requested else "published" if project.get("image") else None
        if args.published:
            source = "published"
        if source:
            project["build"] = source == "local"
        else:
            project.setdefault("build", not project.get("image"))
        if project["build"]:
            if "context" not in project and project.get("image"):
                sibling = config.parent.parent / key
                if not (sibling / "Dockerfile").is_file() and project["deploy"]:
                    raise ValueError(f"{key}: set context or check out {sibling} to build locally")
                project["context"] = str(sibling)
            project.setdefault("context", ".")
        if "port" in project:
            if "ports" in project:
                raise ValueError(f"{key}: choose port or ports")
            port = project.pop("port")
            project["ports"] = [{"port": port, "localPort": port if type(port) is int and port >= 1024 else 8080}]
    addons = settings.get("addons", [])
    if isinstance(addons, dict):
        for key, spec in addons.items():
            if isinstance(spec, dict) and "file" in spec:
                if set(spec) != {"file"} or key in engine.ADDONS:
                    raise ValueError(f"{key}: file must be the only field of a custom add-on")
                addons[key] = yaml.safe_load((config.parent / spec["file"]).read_text())
    options = list(addons.values()) if isinstance(addons, dict) else []
    if isinstance(addons, dict) and isinstance(addons.get("postgres"), dict) and "databases" in addons["postgres"]:
        if "databases" in settings:
            raise ValueError("define databases only once")
        settings["databases"] = addons["postgres"].pop("databases")
    for entry in [*projects.values(), *settings.get("jobs", {}).values(), *options]:
        if not entry:
            continue
        for key in ("context", "overlay"):
            if key in entry:
                entry[key] = str((config.parent / entry[key]).resolve())
        artifact = entry.get("lambda", {}).get("artifact", {})
        if "path" in artifact:
            artifact["path"] = str((config.parent / artifact["path"]).resolve())
    for scope in (settings, settings.get("aws", {})):
        for key, path in scope.get("secrets", {}).items():
            scope["secrets"][key] = str((config.parent / path).resolve())
    return name, settings


class Workspace:
    def __init__(self, config, args):
        self.config = config
        self.key = hashlib.sha256(os.fsencode(config)).hexdigest()[:12]
        self.directory = STATE / self.key
        self.directory.mkdir(parents=True, exist_ok=True)
        self.path = self.directory / "state.json"
        self.state = json.loads(self.path.read_text()) if self.path.exists() else {}
        self.backend = getattr(args, "runtime", None) or self.state.get("runtime")
        if not self.backend:
            self.backend = "kind"
            if sys.platform == "darwin" and shutil.which("container"):
                status = subprocess.run(["container", "cluster", "list", "--quiet"], capture_output=True)
                if status.returncode == 0:
                    self.backend = "apple"
        cluster = getattr(args, "cluster", None)
        if cluster and not SLUG.fullmatch(cluster):
            raise ValueError("invalid cluster name")
        self.cluster = "bothy-" + cluster if cluster else self.state.get("cluster", "bothy-local")
        self.namespace = self.state.get("namespace", "bothy-" + self.key)
        self.context = ("kind-" if self.backend == "kind" else "") + self.cluster
        self.kube = ["kubectl", "--context", self.context, "-n", self.namespace]
        os.environ.update(KUBECONFIG=str(HOME / "clusters" / f"{self.backend}-{self.cluster}.kubeconfig"),
                          BOTHY_CLUSTER=self.backend, EXPECTED_K8S_CONTEXT=self.context,
                          KIND_CLUSTER_NAME=self.cluster, SELECTED_CLUSTER_NAME=self.cluster,
                          BOTHY_IMAGE_BACKEND="apple" if self.backend == "apple" else "docker",
                          BOTHY_LOCAL_REGISTRY="127.0.0.1:" + os.getenv("APPLE_REGISTRY_PORT", "5526"),
                          K8S_NAMESPACE=self.namespace, PYTHON=sys.executable, BOTHY_WORKSPACE=self.key)
        self.ports = {}
        self.reserved = set()
        self.forwarders = []

    def save(self):
        tmp = self.path.with_suffix(".tmp")
        tmp.write_text(json.dumps(self.state, indent=2))
        tmp.replace(self.path)

    def allocate(self, name, port, preferred):
        key = f"{name}:{port}"
        if key in self.ports:
            raise ValueError(f"duplicate service port {key}")
        previous = self.state.get("ports", {}).get(key, {})
        candidates = [preferred]
        if previous.get("requested") == preferred and previous.get("pid"):
            result = subprocess.run(["ps", "-ww", "-p", str(previous["pid"]), "-o", "command="],
                                    capture_output=True, text=True)
            if f"-n {self.namespace} port-forward " in result.stdout:
                self.reserved.add(previous["local"])
                self.ports[key] = {"local": previous["local"], "requested": preferred}
                return previous["local"]
        if previous.get("requested") == preferred:
            candidates.insert(0, previous["local"])
        with socket.socket() as sock:
            for local in candidates + [0]:
                if local in self.reserved:
                    continue
                try:
                    sock.bind(("127.0.0.1", local))
                except OSError:
                    continue
                actual = sock.getsockname()[1]
                if actual not in self.reserved:
                    self.reserved.add(actual)
                    self.ports[key] = {"local": actual, "requested": preferred}
                    return actual
        raise ValueError(f"no free local port for {key}")

    def stop_forwards(self, ports=None):
        if ports is None:
            ports = self.state.get("ports", {})
        for key, entry in ports.items():
            pid = entry.get("pid")
            if not pid:
                continue
            name, port = key.split(":")
            expected = " ".join([*self.kube, "port-forward", "--address=127.0.0.1",
                                 "service/" + name, f"{entry['local']}:{port}"])
            result = subprocess.run(["ps", "-ww", "-p", str(pid), "-o", "command="],
                                    capture_output=True, text=True)
            if result.stdout.strip().endswith(expected):
                try:
                    os.kill(pid, 15)
                except ProcessLookupError:
                    pass
        if ports:
            time.sleep(0.15)

    def forward(self):
        for key, entry in self.ports.items():
            name, port = key.split(":")
            log = self.directory / f"{name}-{port}.log"
            with log.open("wb") as stream:
                proc = subprocess.Popen([*self.kube, "port-forward", "--address=127.0.0.1",
                                         "service/" + name, f"{entry['local']}:{port}"],
                                        stdin=subprocess.DEVNULL, stdout=stream, stderr=stream,
                                        start_new_session=True)
            entry["pid"] = proc.pid
            self.forwarders.append((proc, log))
        for proc, log in self.forwarders:
            for attempt in range(150):
                if proc.poll() is not None:
                    raise ValueError(f"port forward failed: {log.read_text().strip()}")
                if "Forwarding from " in log.read_text():
                    break
                time.sleep(0.1)
            else:
                raise ValueError(f"port forward timed out (see {log})")

    def operate(self, args):
        if not self.state.get("namespace"):
            raise ValueError("start this workspace with bothy up first")
        action = args.action
        if action == "ui":
            import curses
            import dashboard
            if not sys.stdin.isatty() or not sys.stdout.isatty():
                raise ValueError("bothy ui needs a terminal. Use bothy status for plain output")
            curses.wrapper(dashboard.display, self)
            return
        if action in ("ports", "status"):
            if action == "status":
                subprocess.run([*self.kube, "get", "deployments,pods"], check=True)
            for key, entry in self.state.get("ports", {}).items():
                print(f"{key:<28} 127.0.0.1:{entry['local']}")
            return
        if action == "down":
            # Only remove workloads in the namespace created for this checkout.
            owner = subprocess.check_output([*self.kube, "get", "namespace", self.namespace,
                                              "-o", 'jsonpath={.metadata.labels.bothy\\.dev/workspace}'], text=True)
            if owner != self.key:
                raise ValueError(f"refusing to stop unowned namespace {self.namespace}")
            self.stop_forwards()
            subprocess.run([*self.kube, "delete", "deployment,daemonset,job,service",
                            "-l", "bothy.dev/workspace=" + self.key,
                            "--ignore-not-found", "--wait=true"], check=True)
            self.state.update(phase="stopped", ports={})
            self.save()
            print("Stopped. Volumes and secrets retained.")
            return
        if action == "db":
            if not re.fullmatch(r"[A-Za-z_][A-Za-z0-9_-]*", args.database):
                raise ValueError("expected a local database name")
            if args.operation == "connect":
                subprocess.run([*self.kube, "exec", "-it", "deployment/postgres", "--",
                                "psql", "-U", "postgres", "-d", args.database], check=True)
            elif args.operation == "restore":
                if not args.input or not args.replace:
                    raise ValueError("restore requires --input SNAPSHOT and --replace")
                with args.input.open("rb") as archive:
                    if archive.read(5) != b"PGDMP":
                        raise ValueError("expected a PostgreSQL custom-format snapshot")
                env = dict(os.environ, POSTGRES_DUMP=str(args.input.resolve()), POSTGRES_DATABASE=args.database)
                env.pop("POST_RESTORE_SQL", None)
                subprocess.run(["bash", "scripts/setup_addon.sh", "restore"], env=env, cwd=ROOT, check=True)
            else:
                if not args.output:
                    raise ValueError("provide --output for your database snapshot")
                with args.output.open("xb") as out:
                    subprocess.run([*self.kube, "exec", "deployment/postgres", "--", "pg_dump",
                                    "-Fc", "-U", "postgres", "-d", args.database], stdout=out, check=True)
            return
        if not engine.NAME.fullmatch(args.service):
            raise ValueError("invalid service name")
        target = "deployment/" + args.service
        operations = {"logs": ["logs", "--follow", "--tail=100", target],
                      "shell": ["exec", "-it", target, "--", "sh"],
                      "restart": ["rollout", "restart", target]}
        subprocess.run([*self.kube, *operations[action]], check=True)
        if action == "restart":
            subprocess.run([*self.kube, "rollout", "status", target, "--timeout=300s"], check=True)
            if self.state.get("phase") == "running":
                self.ports = {key: entry for key, entry in self.state["ports"].items()
                              if key.startswith(args.service + ":")}
                self.stop_forwards(self.ports)
                self.forward()
                self.save()

    def check(self, selection):
        programs = ["bash", "jq", "kubectl", "kustomize", "skaffold"]
        programs.extend(["kind", "docker"] if self.backend == "kind" else ["container"])
        if "aws-services" in selection["addons"]:
            programs.append("aws")
        if "secrets" in selection["addons"]:
            programs.append("kubeseal")
        for function in selection["functions"].values():
            artifact = function.get("artifact", {})
            if "github" in artifact:
                programs.append("gh")
            if "gitlab" in artifact:
                programs.append("glab")
        missing = sorted({tool for tool in programs if not shutil.which(tool)})
        if missing:
            raise ValueError("install missing tools: " + ", ".join(missing))
        probe = ["docker", "info"] if self.backend == "kind" else ["container", "cluster", "list", "--quiet"]
        if subprocess.run(probe, capture_output=True).returncode != 0:
            raise ValueError("start Docker for Kind" if self.backend == "kind" else "run container system start")
        free = shutil.disk_usage(HOME).free / 2**30
        print(f"Runtime: {self.backend}  Cluster: {self.cluster}  Namespace: {self.namespace}  Free: {free:.1f} GiB",
              flush=True)
        print("Build:", ", ".join(selection["build"]) or "published images only", flush=True)
        print("Add-ons:", ", ".join(selection["addons"] + selection.get("extensions", [])) or "none", flush=True)
        for key, entry in self.ports.items():
            print(f"{key:<28} 127.0.0.1:{entry['local']}", flush=True)

    def launch(self, args):
        name, settings = resolve(self.config, args, self.state.get("sources", {}))
        if args.action in ("up", "dev") and self.state.get("phase") in ("running", "starting", "watching"):
            if (self.backend, self.cluster) != (self.state["runtime"], self.state["cluster"]):
                raise ValueError("run bothy down before changing cluster or runtime")
        print(f"Bothy · {name}", file=sys.stderr)
        live = args.action in ("up", "dev")
        with tempfile.TemporaryDirectory(dir=ROOT / "deployments/k8s/overlays", prefix=".bothy-") as output, \
                (HOME / "setup.lock").open("a") as setup:
            if live:
                fcntl.flock(setup, fcntl.LOCK_EX)
                for statefile in STATE.glob("*/state.json"):
                    if statefile != self.path:
                        saved = json.loads(statefile.read_text())
                        if saved.get("phase") in ("starting", "running", "watching"):
                            self.reserved.update(entry["local"] for entry in saved["ports"].values())
            engine.OUT = Path(output)
            selection_file = engine.OUT / "selection.json"
            os.environ["DEV_SELECTION"] = str(selection_file)
            engine.configure(settings, runtime=live, allocate_port=self.allocate, owner=self.key)
            selection = json.loads(selection_file.read_text())
            if args.action == "render":
                subprocess.run(["bash", "scripts/run_skaffold.sh", "render"], cwd=ROOT, check=True)
                return
            self.check(selection)
            if args.action == "doctor":
                return
            self.stop_forwards()
            selected = [key for key, item in settings["projects"].items() if item["deploy"]]
            selected.extend(selection.get("extensions", []))
            previous = self.state.get("selected", [])
            self.state.update(name=name, path=str(self.config), namespace=self.namespace,
                              runtime=self.backend, cluster=self.cluster, phase="starting", ports=self.ports)
            self.save()
            subprocess.run(["bash", "scripts/setup_cluster.sh"], cwd=ROOT, check=True)
            for key in set(previous) - set(selected):
                if engine.NAME.fullmatch(key):
                    subprocess.run([*self.kube, "delete", "deployment,service", "-l",
                                            f"bothy.dev/workspace={self.key},bothy.dev/project={key}"], check=True)
            self.state.update(selected=selected, builds=selection["build"], projects=list(settings["projects"]))
            self.save()
            fcntl.flock(setup, fcntl.LOCK_UN)
            subprocess.run(["bash", "scripts/prepare_deployments.sh"], cwd=ROOT, check=True)
            if args.action == "dev":
                self.state.update(phase="watching")
                self.save()
                try:
                    subprocess.run(["bash", "scripts/run_skaffold.sh", "dev"], cwd=ROOT, check=True)
                finally:
                    self.state.update(phase="watch ended", ports={})
                    self.save()
            else:
                subprocess.run(["bash", "scripts/run_skaffold.sh", "run"], cwd=ROOT, check=True)
                try:
                    self.forward()
                except BaseException:
                    for proc, _ in self.forwarders:
                        if proc.poll() is None:
                            proc.terminate()
                    raise
                self.state.update(phase="running")
                self.save()
                for key, entry in self.ports.items():
                    print(f"{key:<28} 127.0.0.1:{entry['local']}")
                print("Ready. Run bothy down to stop.")


def run(args):
    if args.action == "init":
        init(args)
        return
    if args.action == "list":
        for path in sorted(STATE.glob("*/state.json")):
            state = json.loads(path.read_text())
            if "namespace" in state:
                print(state["name"], state["runtime"], state["cluster"], state["namespace"],
                      state["phase"], state["path"], sep="\t")
        return
    config = args.file
    if not config:
        config = next((root / "bothy.yaml" for root in [Path.cwd(), *Path.cwd().parents]
                       if (root / "bothy.yaml").is_file()), None)
    if not config or not config.is_file():
        raise ValueError("no bothy.yaml found. Run bothy init or specify -f FILE")
    workspace = Workspace(config.resolve(), args)
    with (workspace.directory / "launch.lock").open("a") as lock:
        if args.action in ("up", "dev", "down", "use", "restart"):
            try:
                fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
            except BlockingIOError:
                raise ValueError("stop the current launch or dev watch first") from None
        if args.action == "discover":
            settings = read_settings(workspace.config)
            for name, project in settings["projects"].items():
                default = "../" + name if project.get("image") else "."
                context = (workspace.config.parent / project.get("context", default)).resolve()
                available = (context / project.get("dockerfile", "Dockerfile")).is_file()
                print(f"{name:<22} {'found' if available else 'missing':<9} {context}")
        elif args.action == "use":
            sources = workspace.state.setdefault("sources", {})
            services = read_settings(workspace.config)["projects"]
            for service in args.services:
                if service not in services:
                    raise ValueError(f"unknown service {service}")
                if args.source == "default":
                    sources.pop(service, None)
                else:
                    sources[service] = args.source
            workspace.save()
            print("Source selection saved for the next up or dev.")
        elif args.action in ("render", "up", "dev", "doctor"):
            try:
                workspace.launch(args)
            except BaseException:
                if workspace.state.get("phase") == "starting" and args.action in ("up", "dev"):
                    workspace.state.update(phase="failed", ports={})
                    workspace.save()
                raise
        else:
            workspace.operate(args)


if __name__ == "__main__":
    os.umask(0o077)
    args = arguments()
    try:
        bootstrap()
    except (OSError, subprocess.CalledProcessError) as exc:
        sys.exit(f"bothy: could not set up Python dependencies: {exc}")
    import yaml
    import configure_dev as engine
    try:
        run(args)
    except KeyboardInterrupt:
        sys.exit(130)
    except (ValueError, OSError, KeyError, TypeError, AttributeError, yaml.YAMLError, subprocess.CalledProcessError) as exc:
        sys.exit(f"bothy: {exc}")

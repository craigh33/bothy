"""Translate the selected projects into Kubernetes resources and Skaffold modules."""

import argparse
import copy
import json
import os
from pathlib import Path
import re
import shlex
import shutil
import sys

import yaml


ROOT = Path(__file__).resolve().parents[1]
OUT = ROOT / "deployments/k8s/overlays/.local-dev"
LOCAL = ROOT / "deployments/k8s/overlays/local"
KUSTOMIZATION = {"apiVersion": "kustomize.config.k8s.io/v1beta1", "kind": "Kustomization"}
ADDONS = ["inotify", "sealed-secrets", "secrets", "postgres", "databases", "valkey",
          "unleash", "ministack", "aws-services", "lgtm"]
PORTS = {"postgres": [5432], "valkey": [6379], "unleash": [4242],
         "ministack": [4566], "lgtm": [3000, 4317, 4318]}
NAME = re.compile(r"[a-z](?:[-a-z0-9]{0,61}[a-z0-9])?\Z")


def write_yaml(path, *docs):
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(yaml.safe_dump_all(docs, sort_keys=False), encoding="utf-8")


def builder(name, project, apple):
    directory = (ROOT / project.get("context", ".")).resolve()
    if not directory.is_dir():
        raise ValueError(f"{name}: build context {directory} does not exist")
    artifact = {"image": name, "context": os.path.relpath(directory, ROOT)}
    if "cgoMain" in project:
        main = project["cgoMain"]
        if not (directory / main).is_dir():
            raise ValueError(f"{name}: missing Go entrypoint {main}")
        script = ROOT / "scripts/build_cgo_ko.sh"
        deps = ["**/*", os.path.relpath(script, directory),
                os.path.relpath(ROOT / "scripts/resources/ko-libvips.Dockerfile", directory)]
        artifact["custom"] = {"buildCommand": shlex.join(["bash", str(script), main]),
                              "dependencies": {"paths": deps, "ignore": [".git", ".git/**"]}}
        return artifact
    if "ko" in project or "custom" in project:
        key = "ko" if "ko" in project else "custom"
        artifact[key] = project[key]
        return artifact
    dockerfile = project.get("dockerfile", "Dockerfile")
    if not (directory / dockerfile).is_file():
        raise ValueError(f"{name}: missing {dockerfile} in {directory}")
    args = project.get("buildArgs", {})
    docker = {"dockerfile": dockerfile, "buildArgs": args}
    secrets = project.get("buildSecrets", [])
    for secret in secrets:
        if not secret.get("id") or (("env" in secret) == ("src" in secret)):
            raise ValueError(f"{name}: each build secret needs id and either env or src")
    if secrets:
        docker["secrets"] = secrets
    if apple:
        command = ["bash", str(ROOT / "scripts/build_apple_image.sh"), dockerfile]
        for key, value in args.items():
            command.extend(["--build-arg", f"{key}={value}"])
        for secret in secrets:
            source = "env" if "env" in secret else "src"
            value = secret[source] if source == "env" else str((directory / secret[source]).resolve())
            command.extend(["--secret", f"id={secret['id']},{source}={value}"])
        artifact["custom"] = {"buildCommand": shlex.join(command),
                              "dependencies": {"dockerfile": {"path": dockerfile, "buildArgs": args}}}
    else:
        artifact["docker"] = docker
    return artifact


def workload(name, project, job, built):
    labels = {"app": name}
    container = {"name": name, "image": name, "imagePullPolicy": "IfNotPresent",
                 **project.get("container", {})}
    if container["name"] != name or container["image"] != name:
        raise ValueError(f"{name}: set the image with the project image field")
    if "env" in project:
        container.setdefault("env", []).extend(
            {"name": k, "value": str(v)} for k, v in project["env"].items())
    ports = project.get("ports", [])
    if ports:
        container["ports"] = [{"name": f"p{i}", "containerPort": p["port"],
                               "protocol": p.get("protocol", "TCP")} for i, p in enumerate(ports)]
    pod = {"containers": [container], **project.get("pod", {})}
    if "containers" in project.get("pod", {}):
        raise ValueError(f"{name}: use container or a custom overlay to define containers")
    if "lambda" in project:
        labels["bothy-component"] = "lambda"
        function = project["lambda"]
        if function.get("artifact") and not built:
            bucket = function.get("bucket", "bothy-lambda-artifacts")
            container.update(command=["/usr/local/bin/aws-lambda-rie"], args=["/var/task/bootstrap"])
            mount = {"name": "function-code", "mountPath": "/var/task"}
            container.setdefault("volumeMounts", []).append(mount)
            pod.setdefault("volumes", []).append({"name": "function-code", "emptyDir": {}})
            pod.setdefault("initContainers", []).append({
                "name": "fetch-function", "image": "alpine:3.21", "command": ["sh", "-ec"],
                "args": ['wget -qO /tmp/code.zip "$BASE/$VERSION.zip"; unzip -oq /tmp/code.zip -d /var/task; chmod +x /var/task/bootstrap'],
                "env": [{"name": "BASE", "value": f"http://ministack:4566/{bucket}/{name}"},
                        {"name": "VERSION", "valueFrom": {"configMapKeyRef": {"name": f"{name}-artifact", "key": "version"}}}],
                "volumeMounts": [mount]})
    template = {"metadata": {"labels": labels}, "spec": pod}
    meta = {"name": name}
    if job:
        pod["restartPolicy"] = "Never"
        return [{"apiVersion": "batch/v1", "kind": "Job", "metadata": meta,
                 "spec": {"template": template, "backoffLimit": 1}}]
    docs = [{"apiVersion": "apps/v1", "kind": "Deployment", "metadata": meta,
             "spec": {"selector": {"matchLabels": {"app": name}}, "template": template}}]
    if ports:
        docs.append({"apiVersion": "v1", "kind": "Service", "metadata": meta,
                     "spec": {"selector": {"app": name}, "ports": [
                         {"name": f"p{i}", "port": p["port"], "targetPort": f"p{i}",
                          "protocol": p.get("protocol", "TCP")} for i, p in enumerate(ports)]}})
    return docs


def configure(settings, *, published=False, runtime=False, allocate_port=None, owner=None):
    if not isinstance(settings, dict) or not isinstance(settings.get("projects"), dict):
        raise ValueError("Expected a projects mapping")
    unknown = settings.keys() - {"projects", "jobs", "addons", "flags", "secrets", "databases", "aws"}
    if unknown:
        raise ValueError(f"Unknown configuration fields: {', '.join(sorted(unknown))}")
    namespace = os.environ.get("K8S_NAMESPACE", "bothy")
    if not NAME.fullmatch(namespace):
        raise ValueError(f"Invalid namespace {namespace}")
    common = {**KUSTOMIZATION, "namespace": namespace}
    if owner:
        common["labels"] = [{"pairs": {"bothy.dev/workspace": owner}}]
    context = os.environ.get("EXPECTED_K8S_CONTEXT", "kind-bothy")
    apple = os.environ.get("BOTHY_IMAGE_BACKEND") == "apple"
    config = yaml.safe_load((ROOT / "skaffold.yaml").read_text())
    config["manifests"]["kustomize"]["paths"] = [os.path.relpath(OUT, ROOT)]
    config["deploy"]["kubeContext"] = context
    config["deploy"]["kubectl"]["defaultNamespace"] = namespace
    selection = {k: settings.get(k, {}) for k in ("flags", "secrets", "aws")}
    selection.update(databases=settings.get("databases", []), build=[], stages=[], functions={},
                     preload=[], addons=[])
    addons = settings.get("addons", [])
    overrides = addons if isinstance(addons, dict) else {}
    requested = set(addons)
    extras = []
    if owner:
        extras = [name for name in overrides if name not in ADDONS]
        requested.difference_update(extras)
    if requested - set(ADDONS):
        raise ValueError(f"Unknown addons: {requested - set(ADDONS)}")
    if settings.get("flags"): requested.add("unleash")
    if settings.get("secrets"): requested.add("secrets")
    if "secrets" in requested: requested.add("sealed-secrets")
    if selection["databases"]: requested.add("databases")
    if {"databases", "unleash"} & requested: requested.add("postgres")
    artifacts, forwards, modules = [], [], []
    used_ports = set()
    def forward(name, port, local):
        if allocate_port and type(local) is int and 1 <= local <= 65535:
            local = allocate_port(name, port, local)
        if type(local) is not int or not 1 <= local <= 65535 or local in used_ports:
            raise ValueError(f"{name}: invalid or duplicate localPort {local}")
        used_ports.add(local)
        forwards.append({"resourceType": "service", "resourceName": name, "namespace": namespace,
                         "port": port, "localPort": local})

    selected = set()
    jobs = settings.get("jobs", {})
    for name, project in [*settings["projects"].items(), *jobs.items()]:
        job = name in jobs
        if name in jobs and name in settings["projects"]:
            raise ValueError(f"Duplicate project and job name {name}")
        if not isinstance(name, str) or not NAME.fullmatch(name) or not isinstance(project, dict):
            raise ValueError(f"Invalid project or job {name}")
        allowed = {"deploy", "build", "image", "tag", "context", "dockerfile", "buildArgs", "buildSecrets", "ko", "custom",
                   "ports", "container", "pod", "env", "overlay", "platform", "lambda", "when", "cgoMain"}
        if project.keys() - allowed:
            raise ValueError(f"{name}: unknown fields {project.keys() - allowed}")
        for key in ("deploy", "build"):
            if key in project and type(project[key]) is not bool:
                raise ValueError(f"{name}: {key} must be true or false")
        if not (project.get("deploy", job) or (published and not job)):
            continue
        if job and "when" in project and not selected.intersection(project["when"]):
            continue
        built = project.get("build", False) and not published
        if job and built:
            raise ValueError(f"{name}: prerequisite jobs require a published image")
        if not job: selected.add(name)
        stage = OUT / ("job-" + name if job else "apps") / name
        ports = project.get("ports", [])
        for p in ports:
            if type(p["port"]) is not int or not 1 <= p["port"] <= 65535:
                raise ValueError(f"{name}: invalid port")
            if p.get("protocol", "TCP") not in ("TCP", "UDP", "SCTP"):
                raise ValueError(f"{name}: invalid protocol")
            if "localPort" in p:
                if job or p.get("protocol", "TCP") != "TCP":
                    raise ValueError(f"{name}: port forwarding requires a TCP service")
                forward(name, p["port"], p["localPort"])
        overlay = dict(common)
        if owner:
            overlay["labels"] = [{"pairs": {"bothy.dev/workspace": owner, "bothy.dev/project": name}}]
        if "overlay" in project:
            source = ROOT / project["overlay"]
            if not (source / "kustomization.yaml").is_file():
                raise ValueError(f"{name}: missing overlay {source}")
            overlay["resources"] = [os.path.relpath(source, stage)]
        else:
            write_yaml(stage / "workload.yaml", *workload(name, project, job, built))
            overlay["resources"] = ["workload.yaml"]
        if built:
            selection["build"].append(name)
            artifacts.append(builder(name, project, apple))
        else:
            reference = project.get("image")
            if not reference or not isinstance(reference, str) or any(c.isspace() for c in reference):
                raise ValueError(f"{name}: specify a published image")
            tag = project.get("tag")
            repository, _, digest = reference.partition("@")
            prefix, slash, leaf = repository.rpartition("/")
            leaf, sep, embedded_tag = leaf.partition(":")
            repository = prefix + slash + leaf
            image = {"name": name, "newName": repository}
            if digest:
                if tag:
                    raise ValueError(f"{name}: choose a tag or digest")
                image["digest"] = digest
            else:
                image["newTag"] = str(tag or embedded_tag or "latest")
            overlay["images"] = [image]
            if project.get("platform"):
                selection["preload"].append({"platform": project["platform"], "dir": str(stage),
                                             "image": image})
        if "lambda" in project:
            requested.add("aws-services")
            function = dict(project["lambda"])
            if built: function.pop("artifact", None)
            selection["functions"][name] = function
            if "artifact" in function:
                overlay["configMapGenerator"] = [{"name": f"{name}-artifact", "literals": ["version=unresolved"]}]
        write_yaml(stage / "kustomization.yaml", overlay)
        if job:
            deploy = copy.deepcopy(config["deploy"])
            kube = ["kubectl", "--context", context, "-n", namespace]
            deploy["kubectl"]["hooks"] = {
                "before": [{"host": {"command": [*kube, "delete", "job", name, "--ignore-not-found"]}}],
                "after": [{"host": {"command": [*kube, "wait", "--for=condition=complete", f"job/{name}", "--timeout=300s"]}}]}
            module = f"job-{name}"
            modules.append({"apiVersion": config["apiVersion"], "kind": "Config", "metadata": {"name": module},
                            "manifests": {"kustomize": {"paths": [os.path.relpath(stage, ROOT)]}}, "deploy": deploy})
            selection["stages"].append(module)
    if not selected:
        raise ValueError("Enable at least one project with deploy: true")
    if selection["aws"]: requested.add("aws-services")
    if "aws-services" in requested: requested.add("ministack")
    selection["addons"] = [name for name in ADDONS if name in requested]
    if selected.intersection(requested):
        raise ValueError("Give projects and enabled addons distinct names")
    for name in extras:
        spec = overrides[name]
        if not NAME.fullmatch(name) or name in settings["projects"] or name in jobs:
            raise ValueError(f"invalid or conflicting add-on name {name}")
        if not isinstance(spec, dict) or spec.keys() - {"image", "container", "pod", "env", "ports"}:
            raise ValueError(f"{name}: custom add-ons support image, env, container, pod and ports")
        if not isinstance(spec.get("image"), str) or not spec["image"] or any(c.isspace() for c in spec["image"]):
            raise ValueError(f"{name}: specify a published add-on image")
        for p in spec.get("ports", []):
            if type(p["port"]) is not int or not 1 <= p["port"] <= 65535 or p.get("protocol", "TCP") != "TCP":
                raise ValueError(f"{name}: expected a TCP port")
            if "localPort" in p:
                forward(name, p["port"], p["localPort"])
        docs = workload(name, spec, False, False)
        docs[0]["spec"]["template"]["spec"]["containers"][0]["image"] = spec["image"]
        target = OUT / "addons" / name
        write_yaml(target / "workload.yaml", *docs)
        write_yaml(target / "kustomization.yaml", {**common, "resources": ["workload.yaml"],
                   "labels": [{"pairs": {"bothy.dev/workspace": owner, "bothy.dev/project": name}}]})
        selection.setdefault("extensions", []).append(name)
    for addon, ports in PORTS.items():
        options = overrides.get(addon) or {}
        source = ROOT / options["overlay"] if "overlay" in options else LOCAL / addon
        target = OUT / "addons" / addon
        addon_overlay = {**common,
                         "resources": [os.path.relpath(source, target)]}
        if addon == "lgtm" and "ministack" in requested:
            addon_overlay["resources"].append(os.path.relpath(LOCAL / "vector", target))
        for key in ("patches", "images"):
            if key in options:
                addon_overlay[key] = options[key]
        if owner and addon == "lgtm" and "ministack" in requested:
            addon_overlay["patches"] = [*addon_overlay.get("patches", []), {
                "target": {"kind": "ClusterRoleBinding", "name": "bothy-vector"},
                "patch": f"- op: replace\n  path: /metadata/name\n  value: bothy-vector-{owner}",
            }]
        if addon in requested:
            for port in options.get("ports", [{"port": p, "localPort": p} for p in ports]):
                forward(addon, port["port"], port["localPort"])
        write_yaml(target / "kustomization.yaml", addon_overlay)
    write_yaml(OUT / "kustomization.yaml", {**KUSTOMIZATION, "namespace": namespace,
               "resources": [f"apps/{name}" for name in sorted(selected)]})
    config["portForward"] = forwards
    if artifacts:
        config["build"]["artifacts"] = artifacts
        if apple:
            config["build"]["local"] = {"push": True}
            config["build"]["insecureRegistries"] = [os.environ["BOTHY_LOCAL_REGISTRY"]]
        if runtime and os.environ.get("BOTHY_CLUSTER") == "apple":
            command = ["bash", str(ROOT / "scripts/load_cluster_images.sh"), sys.executable, *selection["build"]]
            config["manifests"]["hooks"] = {"after": [{"host": {"command": command}}]}
    else:
        config.pop("build")
    state = ROOT / ".bothy" / f"{os.environ.get('BOTHY_CLUSTER')}-{os.environ.get('SELECTED_CLUSTER_NAME')}-{namespace}-functions.json"
    if selection["functions"] or (state.exists() and "ministack" in requested):
        config["deploy"]["kubectl"]["hooks"] = {"after": [{"host": {"command": ["bash", "scripts/setup_addon.sh", "lambdas"]}}]}
    write_yaml(OUT / "skaffold.yaml", *modules, config)
    (OUT / "selection.json").write_text(json.dumps(selection, indent=2) + "\n")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("config", type=Path)
    parser.add_argument("--published", action="store_true", help="use the published image for every project")
    parser.add_argument("--runtime", action="store_true", help="include image loading for a live deployment")
    args = parser.parse_args()
    if os.environ.get("DEV_SELECTION"):
        OUT = Path(os.environ["DEV_SELECTION"]).resolve().parent
    try:
        if args.config == Path("dev.yaml") and not args.config.exists():
            shutil.copyfile(ROOT / "dev.yaml.example", args.config)
        configure(yaml.safe_load(args.config.read_text()), published=args.published, runtime=args.runtime)
    except (ValueError, KeyError, TypeError, OSError, yaml.YAMLError) as error:
        sys.exit(f"Invalid dev configuration: {error}")

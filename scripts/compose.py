"""Translate a literal, single-file Compose stack without reading the user's environment."""
import os
import re

import yaml


def projects_from_compose(path):
    settings = yaml.safe_load(path.read_text())
    if not isinstance(settings, dict) or not settings.get("services"):
        raise ValueError("expected a Compose services mapping")
    extra = settings.keys() - {"services", "version", "name"}
    if extra:
        raise ValueError("unsupported Compose fields: " + ", ".join(sorted(extra)))
    projects = {}
    for name, service in settings["services"].items():
        if not re.fullmatch(r"[a-z](?:[a-z0-9-]{0,61}[a-z0-9])?", name):
            raise ValueError(f"{name}: use a lowercase Kubernetes service name")
        extra = service.keys() - {"image", "build", "ports", "command", "entrypoint", "environment"}
        if extra:
            raise ValueError(f"{name}: unsupported Compose fields: " + ", ".join(sorted(extra)))
        if "$" in str(service):
            raise ValueError(f"{name}: remove Compose interpolation and configure secrets separately")
        project = {}
        if "image" in service:
            project["image"] = service["image"]
        if "build" in service:
            build = service["build"]
            if isinstance(build, str):
                build = {"context": build}
            if build.keys() - {"context", "dockerfile"}:
                raise ValueError(f"{name}: only build.context and build.dockerfile can be imported")
            context = build.get("context", ".")
            if "://" in context or context.startswith(("git@", "~")):
                raise ValueError(f"{name}: use a local build context")
            project.update(build=True, context=os.path.relpath(path.parent / context))
            if "dockerfile" in build:
                project["dockerfile"] = build["dockerfile"]
        if not project:
            raise ValueError(f"{name}: supply an image or a build context")
        for key, destination in [("entrypoint", "command"), ("command", "args")]:
            if key in service:
                value = service[key]
                if not isinstance(value, list) or not value or not all(isinstance(s, str) for s in value):
                    raise ValueError(f"{name}: use list form for {key}")
                project.setdefault("container", {})[destination] = value
        if "environment" in service:
            env = service["environment"]
            if not isinstance(env, dict) or not all(isinstance(v, str) for v in env.values()):
                raise ValueError(f"{name}: use a mapping of literal strings for environment")
            project["env"] = env
        for spec in service.get("ports", []):
            match = re.fullmatch(r"(?:(?:127\.0\.0\.1:)?(\d+):)?(\d+)(?:/tcp)?", str(spec))
            if not match or not all(0 < int(p) <= 65535 for p in match.groups() if p):
                raise ValueError(f"{name}: expected a TCP port or HOST_PORT:PORT")
            host, port = match.groups()
            project.setdefault("ports", []).append({"port": int(port), "localPort": int(host or port)})
        projects[name] = project
    return projects

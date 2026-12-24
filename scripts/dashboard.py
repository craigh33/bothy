"""Interactive view of the current Bothy workspace."""
import curses
import json
import subprocess
import sys
import time


def rows(state, deployments):
    items = []
    for workload in sorted(deployments, key=lambda d: d["metadata"]["name"]):
        name = workload["metadata"]["name"]
        source = "local" if name in state.get("builds", []) else "published"
        if name not in state.get("projects", []):
            source = "add-on"
        ports = ", ".join(str(v["local"]) for k, v in state.get("ports", {}).items() if k.startswith(name + ":"))
        ready = workload.get("status", {}).get("readyReplicas", 0)
        replicas = workload["spec"].get("replicas", 1)
        items.append((name, source, f"{ready}/{replicas}", ports or "-", state.get("sources", {}).get(name, "")))
    return items


def display(screen, workspace):
    screen.timeout(500)
    index, refresh, items, message = 0, 0, [], ""
    while True:
        if time.monotonic() >= refresh:
            state = json.loads(workspace.path.read_text())
            result = subprocess.run([*workspace.kube, "get", "deployments", "-l",
                                     "bothy.dev/workspace=" + workspace.key, "--request-timeout=5s", "-o", "json"],
                                    text=True, capture_output=True)
            if result.returncode:
                raise ValueError(result.stderr.strip())
            items = rows(state, json.loads(result.stdout)["items"])
            refresh = time.monotonic() + 3
        height, width = screen.getmaxyx()
        screen.erase()
        if height < 8 or width < 48:
            screen.addnstr(0, 0, "Enlarge terminal or press q", max(0, width - 1))
            if screen.getch() == ord("q"):
                return
            continue
        index = max(0, min(index, len(items) - 1))
        screen.addnstr(0, 1, f"Bothy  /  {state['name']}  ·  {workspace.backend}  ·  {workspace.namespace}",
                       width - 2, curses.A_BOLD)
        screen.addnstr(2, 1, "SERVICE              SOURCE     READY   PORTS           NEXT LAUNCH", width - 2)
        start = max(0, index - height + 7)
        for i, (name, source, ready, ports, mode) in enumerate(items[start:start + height - 6], start):
            line = f"{name:20.20} {source:10} {ready:7} {ports:15} {mode}"
            screen.addnstr(3 + i - start, 1, line, width - 2, curses.A_REVERSE if i == index else curses.A_NORMAL)
        if not items:
            screen.addstr(3, 1, "No deployments. Start with bothy up.")
        screen.addnstr(height - 2, 1, message, width - 2)
        screen.addnstr(height - 1, 1, "↑↓ select   l logs   s shell   r restart   b local   p published   q quit", width - 2)
        key = screen.getch()
        if key == ord("q"):
            return
        if key in (curses.KEY_UP, ord("k")):
            index -= 1
        elif key in (curses.KEY_DOWN, ord("j")):
            index += 1
        elif items and key in map(ord, "lsrbp"):
            name = items[index][0]
            command = {"l": ["logs"], "s": ["shell"], "r": ["restart"],
                       "b": ["use", "local"], "p": ["use", "published"]}[chr(key)]
            if command[0] == "use" and name not in state.get("projects", []):
                message = "Choose an application to switch source."
                continue
            curses.def_prog_mode()
            curses.endwin()
            try:
                code = subprocess.call([sys.executable, "-E", "-s", "-B", sys.argv[0],
                                        *command, name, "-f", str(workspace.config)])
                message = f"{name} · {' '.join(command)} " + ("complete" if code == 0 else "failed")
            except KeyboardInterrupt:
                message = ""
            finally:
                curses.reset_prog_mode()
                screen.clear()
                refresh = 0

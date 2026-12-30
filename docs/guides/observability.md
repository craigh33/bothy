# Workspace dashboard

[All docs](../README.md) · [Terminal walkthrough](tui.md) · [Desktop walkthrough](../desktop/install.md#open-a-project)

Start the [welcome API](../tutorials/getting-started.md#run-the-welcome-api) with `bothy up`. Run `bothy ui` in the same directory and select `api` with ↑ or ↓. The overview shows its pods, readiness and actual host address. In a second terminal, send a request using the port shown for `api:8080`.

```sh
curl -fsS -X POST http://127.0.0.1:8080/welcome
```

Press `l` to see `Sent welcome email`. Type `/welcome` and press Enter to keep matching lines. Esc clears the filter. The panel refreshes every three seconds. Space pauses automatic updates so you can scroll with PgUp and PgDn.

The overview in Desktop and the TUI uses the same verified addresses as `bothy status --json`. Each service lists its Kubernetes context, namespace, available workspace actions and owned endpoints. “Started in agent mode” records how this run began. Check current approval with `bothy trust status`. In `status --agent --json`, the available workspace actions exclude manual restarts and config watching.

The proxy host is the stable bookmark name. Include the port of the running `bothy proxy` listener. If another client changes the project or switches services while you are confirming an action, reopen the confirmation.

## Wait for a workspace

After starting a workspace, run `bothy wait --timeout 90s --json` from the project directory. Use `-w ID` to select a saved workspace. The default timeout is two minutes. A successful exit means the selected deployments are ready and their saved forwards belong to Bothy and accept TCP connections. Declared HTTP ports must also answer `HEAD /` without a server error. Bothy follows no redirects.

The result separates the launch `phase` from `workloadsReady` and `endpointsReady`. A timeout, cancellation or failed launch exits nonzero. Check `reason`, `context`, `namespace` and `cleanupPending` before retrying. Waiting leaves the workspace in place. Run `bothy down` to stop it.

## Command palette

Run `bothy ui` and press `:` or Ctrl-P. Type a command name and press Enter. The palette works in Library, Workspace, Console and the service list. Save or cancel any service edits first.

### Start a project from the dashboard

1. In a checkout without `bothy.yaml`, search for `init`. Check the directory, choose an image or Compose file if needed, and press Enter then `y`. Bothy writes and opens the config. Review it before launching.
2. If the file already exists, use `open` to select it. Enter `preview` in **Environment** for an isolated workspace, or leave it blank for the default.
3. Run `doctor` to check dependencies. Press Esc to return to search and Ctrl-U to clear it. Run `up` to start, or `dev` to watch local projects. Select a profile and [runtime](../reference/providers.md) as needed. In `dev`, set **Watch config** to **yes** to reload saved changes.
4. Press Enter to review the target and options. Press `y` to launch or Esc to edit. Back on the dashboard, press `t` to switch services or `a` to stop the workspace.

Tab and ↑/↓ move between fields. Use ←/→ to cycle choices, Backspace to delete and Ctrl-U to clear text. Relative paths start where you ran `bothy ui`. For `init`, the Compose file is relative to the chosen directory.

| Task | Search for |
| --- | --- |
| Compare runtimes, browse add-ons or locate repositories | `providers`, `addons`, `discover` |
| Preview services, reset switches or choose image sources | `services`, `reset`, `use` |
| Inspect manifests, pods, events or logs | `render`, `status`, `events`, `logs`, `follow` |
| Check addresses, reconnect forwards or serve HTTP routes | `ports`, `repair`, `proxy` (Esc stops the proxy) |
| Open a shell or restart a deployment | `shell`, `restart` |
| Work with [database snapshots](../reference/dev-config.md#postgresql-snapshots) | `db connect`, `db seed`, `db snapshot`, `db snapshots`, `db restore` |

Shells, database clients and streaming logs use the terminal until you exit the client or interrupt the stream. Only seed or restore trusted files. Confirming a restore replaces objects in the displayed database and can delete data.

## Manage a workspace

In the directory containing `bothy.yaml`, run `bothy ui`. Use `-e preview` to isolate a new environment or press `w` to pick a saved workspace. Press `a` for **Workspace actions**. On the first visit you can also press `a` directly from the service list. Save or cancel any edits first.

Check the workspace and cluster, choose an action and press `y` to confirm. Esc goes back.

| Key | Action |
| --- | --- |
| `s` | Start with `bothy up`. Wait for the deployments to show **Ready**. |
| `x` | Stop the watch and all workspace services with `bothy down`. |
| `r` | Stop and start the whole workspace, keeping its current watch mode. From the dashboard itself, `r` restarts only the selected service. |
| `c` | Start `dev --watch-config` or return to a normal `up` session. **CONFIG WATCH** means saved changes trigger a reload. |

Pressing `q` closes the UI. The workspace and its watch continue running. Reopen `bothy ui` to manage them, or run `bothy down` in the same environment. A watch started by an older Bothy version may need Ctrl-C in its original terminal.

Workspace actions reuse the saved cluster, profile and image choice. Use `up` or `dev` in the [command palette](#command-palette) to change options or allow a registry push for one launch. Stop an existing watch before starting a new one. Watch only trusted files. Reloads can run builds and jobs. Stopping, restarting or leaving a watch can [uninstall Helm releases](manifests.md#release-lifecycle) and delete chart-managed data.

## Switch services

The dashboard lists disabled projects above the live deployments. Press `t` to see every project in the workspace, including those without a deployment. Before the first launch, `bothy ui` opens this panel directly.

From the [two-service example](../tutorials/getting-started.md#share-code-across-services), run `bothy ui -e preview`. Press `a`, `c`, then `y` to enable config watching. Wait until both services are ready.

1. Press `t` and select `web` with ↑/↓ or `j`/`k`.
2. Press Space to disable it. An asterisk marks each unsaved change. Keep at least one project enabled.
3. Press Enter to save all changes together or Esc to discard them. The [config watcher](../reference/cli.md#watch-service-changes) reloads the workspace. Check the live table to see when `web` disappears.
4. To restore `web`, press `t`, select it, press `u` to clear its override and press Enter.

Switches persist across profiles in this workspace. Without config watching, they apply on the next `up` or `dev`. Projects named in `bothy dev NAME` stay enabled for that session. Jobs and add-ons follow the project configuration.

## When a service fails

| What you see | In the UI | From a terminal |
| --- | --- | --- |
| Pod stuck starting | `e` shows events for the service and its current pods. `E` shows warnings across the workspace. | `bothy events --warnings` |
| Restart count rising | `v` shows the previous container’s logs. | `bothy logs api --previous --tail 50 --follow=false` |
| Requests failing | `l` shows recent logs. `L` follows the stream until Ctrl-C. | `bothy logs api` |
| `PortOffline` | Press `:`, type `repair` and press Enter. | `bothy ports --repair` |
| Slow responses | `m` shows CPU and memory samples. | `bothy status --metrics` |

Press F2 or `w`, select a workspace and press Enter. Outside a project, `bothy ui` opens Library. F1 shows the service table and F3 expands the current view. Use `bothy ui -w welcome` to jump to a known workspace. Tab cycles through the five views. Press `?` for help or `q` to quit.

Press `s` for a container shell if the image includes one. On a database add-on, `d` opens the database client. Press `r` then `y` to restart the selected deployment. For projects with both sources, `b` selects a local build and `p` selects the published image for the next launch. Press `u` on the dashboard to restore the configured image choice.

## Read CPU and memory

Bothy requests node summaries from the local Kubernetes API only when you open Metrics or pass `--metrics`. This requires permission to read the node proxy. You can use it without Metrics Server or Grafana. Bothy matches the namespace and current pod IDs, then adds up usage across replicas. A dash means at least one sample is missing. Try again after startup.

CPU is in millicores (1,000 equals one core). Memory is the working set in MiB. The two graphs scale independently and keep up to 60 samples per service while you view metrics in this workspace. For scripts, `bothy status --metrics --json` returns `usage.cpuMillicores` and `usage.workingSetBytes`. Missing samples omit `usage`.

## Add Grafana to the welcome API

In `examples/welcome/`, create `bothy.local.yaml` next to `bothy.yaml`. This [local override](../reference/projects.md#files-and-overrides) replaces the connection list, so keep Mailpit.

```yaml
projects:
  api:
    connect: [mailpit, lgtm]
```

Run `bothy up` again. The first image download can take several minutes. Repeat the POST above, run `bothy ui`, select `api` and press `g`. Open the displayed URL. It uses the host port assigned to `lgtm:3000` and filters **Bothy Services** to `api`. Allow a few seconds for the first logs to arrive. You can also find the dashboard through Grafana’s dashboard search.

Alloy sends pod logs to Loki. The welcome API writes to stderr, so you should see the email log and a log rate. Its metric and trace panels stay empty until you instrument the application.

For your own service, `connect: [lgtm]` starts the stack and supplies these settings to an OpenTelemetry SDK that supports environment configuration.

| Variable | Value for the API |
| --- | --- |
| `OTEL_SERVICE_NAME` | `api` by default. Keep it aligned with the project name to see logs and telemetry under the same filter. |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | `http://lgtm:4318` inside the cluster |
| `OTEL_EXPORTER_OTLP_PROTOCOL` | `http/protobuf` |

Export metrics to see active series in Prometheus and spans to see traces in Tempo. For a process running on your laptop, use the address from `bothy ports` for `lgtm:4318` (HTTP) or `lgtm:4317` (gRPC). To collect workspace logs without changing application settings, add `addons: [lgtm]` at the top level instead.

The telemetry store is temporary. Replacing the LGTM pod discards its data. To go back to the example, remove the local override and run `bothy down` followed by `bothy up`.

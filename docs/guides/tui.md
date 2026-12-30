# Bothy in the terminal

[All docs](../README.md) · [Desktop walkthrough](../desktop/install.md#open-a-project) · [Dashboard controls](observability.md)

Use `bothy ui` to start a workspace, check a service and change what runs next. This walkthrough uses the [shop example](../../examples/shop/bothy.yaml) and the same `preview` environment as Desktop. The screenshots show sample data. Your ports and namespace may differ.

The screenshots and F1–F3 shortcuts show the next release. In v0.9.0 use `w` for saved workspaces and `l` for logs. Bothy needs at least 44 columns and 12 rows. Resize for more detail or set `NO_COLOR=1` to keep terminal colours.

## Open and start

[Install the CLI](../tutorials/getting-started.md#install) and start your container engine. Run this command from the repository root.

```sh
bothy ui -f examples/shop/bothy.yaml -e preview
```

The first visit opens **Service switches**. Leave `api` and `worker` enabled. Press `a` to see **Workspace actions**. Check that the target is `shop@preview`, press `s` for **Start**, then `y` to confirm. If Desktop already started this workspace, go straight to the dashboard.

![Workspace actions for shop@preview with Start selected and Stop and Restart unavailable before launch](../images/tui/actions.png)

In your own project, run `bothy ui` beside the configuration file. Press F2 or `w` to open **Library** and choose a saved workspace, or `:` to [open a file or create a project](observability.md#start-a-project-from-the-dashboard).

## Check the API

In **Workspace** (F1), wait for **3/3 ready**. PostgreSQL stores orders, the API accepts them and the worker marks them processed. Use ↑ or ↓ to select `api`. **Overview** shows the host address beside `api:3000`.

![Dashboard showing three ready services, the selected API pod and its HTTP address on port 3000](../images/tui/dashboard.png)

Open that address with `/orders` appended. A fresh shop returns `[]`. Press `l` for logs, `e` for events or `1` for the overview. If a service stays unready, [check its events and previous logs](observability.md#when-a-service-fails).

Press F3 for **Console**. It gives the selected view more room. Use ↑/↓ to switch services, Tab to change views and `/` to filter output. F1 returns to the table with the same service and filter.

![Console with the API selected beside the worker and PostgreSQL, showing sample requests to the orders endpoint](../images/tui/console.png)

## Change what starts next

Press `t`, select `worker` and press Space. The asterisk marks an unsaved change. **Switch** now says **Disabled** while **Last seen** still says **Ready**. Status updates pause during editing.

![Service switches with one pending override for worker and the API still enabled](../images/tui/switches.png)

- Press Esc to discard the edit, or Enter to save it. To apply it now, press `a`, `r`, then `y` to restart the workspace. On the dashboard, `r` alone targets one service.
- To restore the default, press `t`, select `worker`, press `u` and Enter, then restart again.
- To reload on save, [enable config watch](observability.md#manage-a-workspace) with `a`, `c`, then `y`. Only watch trusted projects. Changes can run builds and jobs.

## Stop and exit

From the dashboard, press `a`, `x`, then `y` to stop the workspace and its watch. Press `q` to quit. Quitting alone leaves both running. Press `?` for keyboard help.

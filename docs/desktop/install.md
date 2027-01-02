# Bothy Desktop

[All docs](../README.md) · [Settings](settings.md) · [Terminal walkthrough](../guides/tui.md)

Bothy Desktop manages the same workspaces as `bothy ui` on macOS and Linux. Build it from a checkout until signed releases are available. Run the commands below from the repository root. Use Go 1.26 or newer, Make and the [runtime tools](../tutorials/getting-started.md#install) for your project.

## macOS

Install Xcode Command Line Tools with `xcode-select --install` if needed. Build and open the app.

```sh
make desktop-package
open dist/Bothy.app
```

You can move `Bothy.app` to Applications. It includes a matching copy of the CLI in `Contents/Helpers`. The existing Homebrew formula continues to own the `bothy` command.

## Linux

On Ubuntu or Debian, install the [Fyne build dependencies](https://docs.fyne.io/started/quick/) and run the app.

```sh
sudo apt-get install gcc pkg-config libgl1-mesa-dev xorg-dev libwayland-dev libxkbcommon-dev
make desktop-package
./dist/desktop/bothy-desktop
```

To install elsewhere, extract `dist/bothy-desktop_linux_<arch>.tar.gz` into its own directory. Keep `bothy-desktop` and `bothy` together.

## Open a project

Start your container engine. From the repository root, build the app and open the [shop example](../../examples/shop/bothy.yaml) in an isolated environment. This works on both platforms.

```sh
make desktop
./dist/desktop/bothy-desktop -f examples/shop/bothy.yaml -e preview
```

**Workspace** opens `shop@preview`. Opening the file leaves services stopped on the first visit. If you already started this workspace in the [terminal](../guides/tui.md), Desktop shows the same running services.

For your own app, choose **Library** → **Open bothy.yaml** or **New project**. For a new project, choose Dockerfile, image or Compose and check the detected services and ports. Leave **Environment** blank for the default workspace.

## Start and inspect the shop

Choose **Start** and confirm the target. For a specific [profile](../reference/projects.md) or [cluster](../reference/providers.md), choose **…** → **Start with options** or **Develop with options**.

Wait for `api`, `worker` and `postgres` to show **Ready**. Select `api`. **Overview** shows its address and pod. Open **Deployment details** for the full image, cluster context and saved settings. These screenshots use sample data. Your ports and namespace may differ.

![Shop workspace showing three ready services and the API address in Overview](../images/desktop/workspace.png)

Open the API address with `/orders` appended. A fresh shop returns `[]`. Select **Logs** to check the request or **Events** to diagnose startup. **Metrics** and **Warnings** cover the whole workspace.

## Read logs in Console

Select **api → Logs** in Workspace or open **Console** for more room. Both views wrap long requests by default. Clear **Wrap lines** for one row per record. Select any part of a request to read and copy the original line, including its full timestamp. **Previous** shows the last container’s output.

![Console showing the API logs, service list and resource charts](../images/desktop/console.png)

Scroll up to read earlier requests. Desktop keeps the same request in view while it remains in the recent log history. Return to the bottom to follow new lines. Switching services preserves each filter and reading position.

For a separate stream, choose **Actions → Follow logs**. Scrolling up pauses the display. Choose **Jump to latest** to resume. Copying logs preserves the original line breaks.

## Change what starts next

In **Workspace**, turn off `worker` under **Next start**. **Live** still shows **Ready** because the running worker has yet to change. PostgreSQL is an add-on, so it has no switch.

![Worker switched off with one pending change and the Save for next start button visible](../images/desktop/switches.png)

- Choose **Discard** to undo the edit, or **Save for next start** and **…** → **Restart** to apply it now. The API still accepts orders while the worker is off.
- To restore the worker, use the undo arrow on its row, save and restart.
- For automatic reloads, enable **Watch config** before editing and choose **Save & reload**. Only watch trusted projects. Changes can run builds, jobs and [Helm removals](../guides/manifests.md#release-lifecycle).

## Stop and reopen

Choose **Stop** to shut down the workspace and its watch. Quitting Desktop closes terminals and log sessions. Deployed services and detached watches keep running.

**Library** lists saved workspaces and recent files for the current [Bothy home](../guides/observability.md). Use **Recent** or **Saved** to narrow the list. Select a row, or press Enter on a single search result. The arrow beside the workspace name switches between saved environments for the same file.

![Library showing two environments for shop and the current workspace](../images/desktop/library.png)

The next launch reopens the last project unless you provide a file. **Recent** → **Clear recent** forgets local history and leaves saved workspaces intact.

Relative paths start beside the open config. Compose paths start in the selected directory. Before opening a project, browse or use an absolute path.

## Controls

- Use Command on macOS or Ctrl on Linux with **O** to open, **N** to create, **S** to save service changes, **F** to find services, workspaces or output, or **K** to search **Commands**. Use the arrow keys and Enter to choose a command. Review the path and destination before restoring a database.
- Workspace and Console refresh every three seconds. Pause or refresh from the lower left. Hide charts with the eye icon to stop requesting optional measurements. Live logs have a separate pause control.
- Open [Settings](settings.md) for light and dark themes, interface and terminal sizes, and language. Use the same settings file on macOS and Linux.

Quit before updating a build. On Linux replace both executables together.

Only [release maintainers](../development/desktop-release.md) need Apple signing credentials. The macOS cask installs a pre-signed app and its matching CLI.

# Bothy Desktop

[All docs](../README.md)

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

On either platform, `make desktop` builds the two executables without packaging. Try the example in an isolated environment.

```sh
./dist/desktop/bothy-desktop -f examples/welcome/bothy.yaml -e preview
```

**Workspace** opens `shop@preview`. Opening a project does not deploy it.

1. In **Library**, choose **Open bothy.yaml** or **New project**. For a new project, pick Dockerfile, image or Compose and review the detected services and ports. Leave Environment blank for the default workspace.
2. Choose **Start** to use the saved options. For a [profile](../reference/projects.md) or [cluster](../reference/providers.md), open **…** and choose **Start with options** or **Develop with options**. Check the target before confirming.
3. **Live** shows the observed service state. Tick or clear a checkbox to stage a change. **Default** clears an override. Choose **Save for next start** or **Save & reload** when **Watch config** is active. Only watch trusted projects. Saved changes can trigger builds, jobs and Helm removals.
4. Select a service for details. In **Console**, filter **Logs** or **Events**. Choose **Previous** for the last container. Use **Actions** for a shell or live logs. The bottom **Metrics** and **Warnings** cover the workspace.
5. Choose **Stop** to shut down the workspace. Use **…** to restart it. Quitting the app closes terminals and log sessions. Deployed services and detached watches keep running.

**Library** lists saved workspaces and recent files for the current [Bothy home](../guides/observability.md). The next launch reopens the last project unless you provide a file. **Clear recent** forgets local history and leaves saved workspaces intact.

Relative paths start beside the open config. Compose paths start in the selected directory. Before opening a project, browse or use an absolute path.

## Controls

- Use Command on macOS or Ctrl on Linux with **O** to open, **N** to create, **S** to save service changes or **K** to search **Commands**. Use the arrow keys and Enter to choose a command. Review the path and destination before restoring a database.
- Workspace and Console refresh every three seconds. Pause or refresh from the lower left. Hide charts in Console to stop requesting optional measurements. Live logs have a separate pause control.
- Open [Settings](settings.md) for light and dark themes, interface and terminal sizes, and language. Use the same settings file on macOS and Linux.

Quit before updating a build. On Linux replace both executables together.

Only [release maintainers](../development/desktop-release.md) need Apple signing credentials. The macOS cask installs a pre-signed app and its matching CLI.

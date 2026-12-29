# Bothy Desktop

Bothy Desktop manages the same workspaces as `bothy ui` on macOS and Linux. Build it from a checkout until signed releases are available. Run the commands below from the repository root. Use Go 1.26 or newer, Make and the [runtime tools](getting-started.md#install) for your project.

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

The dashboard shows the welcome project in the `preview` environment. Opening a project does not deploy it.

1. Choose **Open project** for another `bothy.yaml`, or **New project** to create one from a Dockerfile, image or Compose file. Leave Environment blank for the default workspace.
2. Use **Start** for the saved launch settings. For a [profile](projects.md) or [cluster](providers.md), choose **Launch options**, then **Start with options** (`up`) or **Develop with options** (`dev`). Review the target before confirming.
3. **Live** shows what is running. Stage changes using the checkboxes or choose **Default** to remove an override. Choose **Save for next start** or, with **Watch config** active, **Save & reload** (Command/Ctrl+S). Only enable watching on trusted projects. Saved changes can run jobs or remove Helm releases.
4. Select a service to see ports, logs, events and metrics. Use **Actions** for a shell or live logs. **All tools** also offers workspace checks, rendered manifests, database connections, seeds, snapshots and restores. Check the full path and destination database before confirming a restore.
5. Choose **Stop** to shut down the workspace. For the example, the CLI equivalent is `./dist/desktop/bothy down -f examples/welcome/bothy.yaml -e preview`.

Relative file paths start beside the open project config. Compose paths start in the chosen directory. Before opening a project, browse for a file or enter an absolute path.

**Auto refresh** polls the selected workspace every three seconds. Metrics are sampled while the Metrics pane is selected. Pausing live logs freezes the display. Copy logs includes up to 1,000 retained lines or 256 KiB, including text clipped on screen.

Quitting closes terminal and log sessions. Services and dev watches continue until you stop them. To update a local build, quit and rebuild from the new checkout. On Linux replace both executables together. Workspace data stays in the same [Bothy home](observability.md).

Use Command on macOS or Ctrl on Linux with **O** to open a project, **N** to create one and **K** to search tools.

Only [release maintainers](desktop-release.md) need Apple signing credentials. The macOS cask installs a pre-signed app and its matching CLI.

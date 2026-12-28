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
3. Tick the services to enable and choose **Apply**. The undo arrow restores the project default. **Live state** shows what is running. Changes take effect on the next launch unless **Watch config** is active. Only enable watching on trusted projects. Saved changes can run jobs or remove Helm releases.
4. Select a service to see ports, logs, events and metrics. Use **Actions** for a shell or live logs. **All tools** also offers workspace checks, rendered manifests, database connections, seeds, snapshots and restores. Check the destination database before confirming a restore.
5. Choose **Stop** to shut down the workspace. For the example, the CLI equivalent is `./dist/desktop/bothy down -f examples/welcome/bothy.yaml -e preview`.

**Auto refresh** polls the selected workspace every three seconds. Metrics are sampled while the Metrics pane is selected. Pausing live logs freezes the display. Copy logs includes up to 1,000 retained lines or 256 KiB, including text clipped on screen.

Quitting closes terminal and log sessions. Services and dev watches continue until you stop them. To update a local build, quit and rebuild from the new checkout. On Linux replace both executables together. Workspace data stays in the same [Bothy home](observability.md).

Use Command on macOS or Ctrl on Linux with **O** to open a project, **N** to create one and **K** to search tools.

## Prepare a Homebrew release

Maintainers need an Apple Developer ID Application identity and a configured [notary profile](https://developer.apple.com/documentation/security/customizing-the-notarization-workflow). On each supported Mac architecture, check out the reviewed release tree and set `VERSION` to the stable tag, `IDENTITY` to the signing identity and `NOTARY_PROFILE` to the Keychain profile name.

```sh
make desktop-package VERSION="$VERSION"
app=dist/Bothy.app
codesign --force --options runtime --timestamp --sign "$IDENTITY" "$app/Contents/Helpers/bothy"
codesign --force --options runtime --timestamp --sign "$IDENTITY" "$app"
ditto -c -k --keepParent "$app" dist/submit.zip
xcrun notarytool submit dist/submit.zip --keychain-profile "$NOTARY_PROFILE" --wait
```

After Apple accepts the submission, staple the ticket and create the final archive.

```sh
xcrun stapler staple "$app"
ditto -c -k --keepParent "$app" "dist/bothy-desktop_darwin_$(go env GOARCH).zip"
```

Collect the final ARM64 and/or AMD64 ZIPs in one Mac's `dist/` directory. Run `make desktop-cask VERSION="$VERSION"` to verify the bundles and write `dist/bothy-desktop.rb` with SHA-256 checksums for the included architectures.

Publish those exact ZIPs on the matching GitHub release before proposing the generated file as `Casks/bothy-desktop.rb`. Test `brew install --cask craigh33/bothy/bothy-desktop` with the [Bothy tap](getting-started.md#install), then verify that uninstalling the cask leaves the CLI and workspaces intact.

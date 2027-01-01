# Desktop settings

[All docs](../README.md)

For project profiles, service switches and image sources, use [workspace presets](../reference/cli.md#share-workspace-settings) in **Commands**.

Choose the gear icon in [Bothy Desktop](install.md) to choose light and dark themes, size the interface and terminal independently, or change language. Choices save immediately. **Reset settings** restores the defaults below.

Choose **System** to follow the operating system and select a theme for each mode. Change **Interface text** for buttons and labels, or **Logs & terminal** for command output. Check the preview before choosing **Done**.

![Appearance dialog with System mode, Birch for light, Loch for dark and separate interface and terminal text sizes](../images/desktop/settings.png)

## Sync with your dotfiles

On macOS and Linux, Bothy defaults to `~/.bothy/desktop.yaml`. An existing `~/.config/bothy/desktop.yaml` remains active until you move it or create the new file. An absolute `XDG_CONFIG_HOME` moves the file to `$XDG_CONFIG_HOME/bothy/desktop.yaml`. Bothy creates it on your first change. You can symlink it to a writable file in your dotfiles repository. The file excludes workspace paths, permissions and credentials.

```yaml
mode: system       # system, light, dark
lightTheme: Birch  # Birch, Heather
darkTheme: Loch    # Loch, Peat
textScale: 100     # 90, 100, 115, 125, 150, 175, 200 (%)
codeSize: 13       # 12, 13, 14, 16, 18, 20, 24, 26 (px)
language: system   # system, en-GB, de
```

Omit any field to use its default. Saving from the app rewrites all six fields and removes YAML comments. Reopen **Settings** after editing the file elsewhere. Bothy reports invalid files and conflicting edits without overwriting them.

## Try it in isolation

From a checkout with the [desktop build tools](install.md), run

```sh
make desktop
tmp="$(mktemp -d)"
XDG_CONFIG_HOME="$tmp/config" BOTHY_HOME="$tmp/state" ./dist/desktop/bothy-desktop
```

Change a theme, quit and inspect `"$tmp/config/bothy/desktop.yaml"`. Run the last command again in the same shell to verify the theme persists.

# Working on Bothy

[All docs](../README.md)

To use Bothy in an application, start with [your first project](../tutorials/getting-started.md) or the [project settings](../reference/projects.md). For changes to Bothy itself, read [Contributing](../../CONTRIBUTING.md) and work from the repository root.

## Build and test

```sh
go build -o ./bothy ./cmd
./bothy version
make test
go vet -tags integration ./...
```

`make test` and `make lint` generate unit test doubles in `tests/mocks` with the pinned version of [Mockery](../../.mockery.yml). Run `make generate-mocks` before using `go test` directly in a fresh checkout. Add interfaces beside their callers and list them in the Mockery configuration.

`make coverage` reports coverage for the internal packages and writes `coverage.out`. Run the tool integrations with Helm and kubectl using temporary state.

```sh
BOTHY_HOME="$(mktemp -d)" go test -count=1 -tags integration ./tests/integration -skip '^TestKind$'
```

The HTTPS and OCI fixtures use Linux’s certificate trust override. [CI](../../.github/workflows/test.yaml) runs those tests and the full Kind suite on a disposable runner. The Kind test builds images and creates workspaces. CI deletes the cluster during cleanup. Keep it off shared clusters.

For [Bothy Desktop](../desktop/install.md), install the native build dependencies and run `make desktop-lint desktop-test desktop-package`. Only the graphical client and terminal adapter need the `desktop` build tag. Check the packaged executable with `--smoke-test` to open and close the window and verify the bundled helper without contacting Kubernetes. Use `--check-bundle` to check the paired CLI on a host without a graphics display.

## Package guide

[cmd/main.go](../../cmd/main.go) starts the CLI. The [workspace](../../internal/workspace) locks local state and selects the deployment path. Kubernetes launches use the [embedded templates](../../deployments) to build a Skaffold plan. Compose launches use a separate [Compose plan](../../internal/deploy/compose).

| Change | Start here |
| --- | --- |
| Command flags and output | [cli](../../internal/cli), [tables and JSON](../../internal/cli/output) |
| Project generation and discovery | [project](../../internal/project), [checkout paths and identity](../../internal/project/checkout) |
| Compose lifecycle and local invocation | [compose](../../internal/deploy/compose), [function](../../internal/cloud/function), [workspace](../../internal/workspace/invoke.go) |
| YAML fields, defaults and validation | [config](../../internal/project/config) |
| Config watching | [file changes](../../internal/workspace/watch), [reloads](../../internal/workspace/watch.go) |
| Infrastructure exports | [infrastructure](../../internal/project/infrastructure) |
| Portable preset files and diffs | [library](../../internal/workspace/library), [workspace settings](../../internal/workspace/settings.go) |
| Workspace identity and port forwards | [workspace](../../internal/workspace), [store](../../internal/host/store), [proxy](../../internal/workspace/proxy) |
| Skaffold plans and Kubernetes resources | [stack](../../internal/deploy/stack), [manifest](../../internal/deploy/manifest), [helm](../../internal/deploy/helm) |
| Cluster lifecycle, subprocesses and images | [cluster](../../internal/deploy/cluster), [command](../../internal/host/command), [images](../../internal/deploy/images) |
| Standalone team pipelines | [skaffold](../../internal/deploy/skaffold) |
| Private preview lifecycle | [Platform integration](private-previews.md), [review and sharing](../../internal/app/sharing), [broker](../../internal/preview/broker) |
| Database, AWS emulation and feature flags | [postgres](../../internal/addons/postgres), [ministack](../../internal/cloud/ministack), [unleash](../../internal/addons/unleash) |
| Local Google and Azure resources | [Declarations](../../internal/project/config/resources.go), [emulator clients](../../internal/cloud/emulator) |
| Queue delivery, retries and poison destinations | [queue](../../internal/cloud/queue), [emulator adapters](../../internal/cloud/emulator), [workspace](../../internal/workspace/queue.go) |
| MongoDB credentials and storage | [mongodb](../../internal/addons/mongodb), [replica set configuration](../../internal/project/config/mongodb.go) |
| Service health and metrics | [status](../../internal/workspace/status) |
| Explicit read-only attachments to team deployments | [linked](../../internal/workspace/linked) |
| Interactive clients and workspace operations | [app](../../internal/app) |
| Terminal input and rendering | [tui](../../internal/tui), [service details and metrics](../../internal/tui/detail) |
| Desktop widgets, artwork and host integration | [ui](../../internal/desktop/view/ui), [assets](../../internal/desktop/assets), [platform](../../internal/desktop/platform) |
| Desktop packaging | [command](../../tools/desktop), [macOS](../../tools/desktop/internal/macos), [Homebrew](../../tools/desktop/internal/homebrew) |
| Checkout Make targets | [tools/checkout](../../tools/checkout) |
| Release archives and verification | [tools/release](../../tools/release) |

### Kubernetes resources

Use `bothy addons` to see the service catalogue. Each service has one source for its Kubernetes workload.

| Resource | Where to edit it |
| --- | --- |
| Image presets such as MongoDB, Redis and Pub/Sub | [Service catalogue](../../internal/project/config/services.go) and [cloud presets](../../internal/project/config/cloud.go). The [renderer](../../internal/deploy/stack/project.go) generates their manifests. |
| PostgreSQL, Valkey, Unleash, MiniStack and LGTM | [Kustomize bases](../../deployments/k8s/base). LGTM includes Vector when MiniStack is enabled. Bothy applies storage claims separately to retain data. |
| Kind configuration and Apple Container storage | [Local cluster setup](../../deployments/k8s/overlays/local). Existing clusters skip this step. |

The CLI embeds these files. Each run generates workspace overlays under `deployments/k8s/overlays/.bothy-*` in the installed bundle. The checkout’s `make dev-config` writes `.local-dev` instead. To verify the bundle offline, run `go test -tags integration ./tests/integration -run TestRenderServiceCatalog` with kubectl installed.

### Desktop features

[Desktop startup](../../cmd/bothy-desktop/main.go) connects the shared client to Fyne. Views own widgets and dispatch callbacks on the UI thread. View models own state and actions and have no Fyne dependencies. [Messages](../../internal/desktop/i18n) and [portable preferences](../../internal/desktop/preferences) are shared across features.

| Feature | View | View model |
| --- | --- | --- |
| Recent projects and saved workspaces | [library](../../internal/desktop/view/library) | [library](../../internal/desktop/viewmodel/library) |
| Appearance and language | [settings](../../internal/desktop/view/settings) | [settings](../../internal/desktop/viewmodel/settings) |
| Workspace navigation, services and metrics | [workspace](../../internal/desktop/view/workspace) | [workspace](../../internal/desktop/viewmodel/workspace) |
| Tool search, forms and confirmation | [tools](../../internal/desktop/view/tools) | [tools](../../internal/desktop/viewmodel/tools) |
| Shells, database consoles and logs | [session](../../internal/desktop/view/session) | [session](../../internal/desktop/viewmodel/session) |

#### Desktop layout

Use the [shared controls](../../internal/desktop/view/ui) before introducing a new widget. Keep spacing on the four-point scale in [layout.go](../../internal/desktop/view/ui/layout.go). Use 4 for tightly related elements, 8 between controls, 12 inside panels and rows, 16 between groups and 20 at the window edge. Count the padding already provided by labels and buttons.

- Use `Line` for single-line labels in rows, `Button` for actions and `SelectField` for dropdowns. Centre the text, icon and hit area together at each text scale.
- Use `Tab` for navigation and filters. Keep the icon and caption inside one focus and hover target.
- Use `Panel` or `Surface` for sections. Give headers and rows the same column layout and reserve space for the scrollbar.
- Use `Dialog` for forms and reviews. Keep the actions visible, let prose wrap at words and focus Cancel for confirmations.
- Use `LogView` for output. Keep search and copy tied to original records. Preserve the reader’s place when lines wrap or the oldest records expire.

Run the native app with [shop](../desktop/install.md#start-and-inspect-the-shop) before submitting visual changes. Check Workspace, Library, Console and Follow logs. Try a narrow window, larger text, both colour modes and German labels. Scroll back through a full log history, wait for new requests, resize and return to the bottom. Check the same request stays in view while it remains in history.

### Build a client

Use [internal/app](../../internal/app) from a Go frontend in this repository. See the [headless client tests](../../tests/integration/app_test.go) for a working example.

- Open a config with `Project` or select a saved workspace with `Workspaces` and `Open`. Read typed service rows, metrics, logs and endpoints with `Inspect`. Stage switches with `OpenSelection`, then call `Save`.
- Render the fields from `Tools`. Pass the chosen ID and values to `Prepare`. Show the target, effective values and any `Plan.Confirmation()` warning before calling `Client.Run`. Use `Client.Transition` for confirmed lifecycle actions.
- Set `Client.Home` to the workspace home and `Client.Binary` to a trusted absolute path to the matching Bothy executable. Commands run in separate processes to isolate Kubernetes settings. Provide terminal streams for interactive tools. Other commands return a workspace or a bounded transcript. A dev worker can outlive its client.

## GitHub releases

Once CI passes on `main`, Release Please uses Conventional Commits to prepare the changelog and version. Check both in the release PR. After merge, CI verifies the tested source tree and publishes macOS and Linux archives for ARM64 and AMD64 with the manifest and checksums. Each archive contains `bothy` and [`LICENSE.md`](../../LICENSE.md).

For manual tags, publish a candidate such as `v0.2.0-pre.1` first. The stable tag must match its repository, version and Git tree.

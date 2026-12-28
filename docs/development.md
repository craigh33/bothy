# Working on Bothy

To use Bothy in an application, start with [your first project](getting-started.md) or the [project settings](projects.md). For changes to Bothy itself, read [Contributing](../CONTRIBUTING.md) and work from the repository root.

## Build and test

```sh
go build -o ./bothy ./cmd
./bothy version
make test
go vet -tags integration ./...
```

`make test` and `make lint` generate unit test doubles in `tests/mocks` with the pinned version of [Mockery](../.mockery.yml). Run `make generate-mocks` before using `go test` directly in a fresh checkout. Add interfaces beside their callers and list them in the Mockery configuration.

`make coverage` reports coverage for the internal packages and writes `coverage.out`. Run the tool integrations with Helm and kubectl using temporary state.

```sh
BOTHY_HOME="$(mktemp -d)" go test -count=1 -tags integration ./tests/integration -skip '^TestKind$'
```

The HTTPS and OCI fixtures use Linux’s certificate trust override. [CI](../.github/workflows/test.yaml) runs those tests and the full Kind suite on a disposable runner. The Kind test builds images and creates workspaces. CI deletes the cluster during cleanup. Keep it off shared clusters.

For [Bothy Desktop](desktop-install.md), install the native build dependencies and run `make desktop-lint desktop-test desktop-package`. Only the graphical client and terminal adapter need the `desktop` build tag. Check the packaged executable with `--smoke-test` to open and close the window and verify the bundled helper without contacting Kubernetes. Use `--check-bundle` to check the paired CLI on a host without a graphics display.

## Package guide

For `bothy up` and `bothy dev`, [cmd/main.go](../cmd/main.go) starts the CLI. The CLI selects a workspace and reads the project configuration. The workspace locks its state and asks the stack to generate a plan using the [embedded resources](../deployments). Skaffold runs that plan. The dashboard and status commands read the same saved state.

| Change | Start here |
| --- | --- |
| Command flags and output | [cli](../internal/cli) |
| Project generation, Compose and discovery | [project](../internal/project) |
| YAML fields, defaults and validation | [config](../internal/config) |
| Workspace identity and port forwards | [workspace](../internal/workspace), [store](../internal/store), [proxy](../internal/proxy) |
| Skaffold plans and Kubernetes resources | [stack](../internal/stack), [manifest](../internal/manifest), [helm](../internal/helm) |
| Cluster lifecycle, subprocesses and images | [cluster](../internal/cluster), [command](../internal/command), [images](../internal/images) |
| Database, AWS emulation and feature flags | [postgres](../internal/postgres), [ministack](../internal/ministack), [unleash](../internal/unleash) |
| Service health and metrics | [status](../internal/status) |
| Interactive clients and workspace operations | [app](../internal/app) |
| Terminal input and rendering | [tui](../internal/tui) |
| Desktop state and actions | [viewmodel](../internal/desktop/viewmodel) |
| Desktop windows, terminal and helper | [view](../internal/desktop/view), [platform](../internal/desktop/platform) |
| Desktop packaging and cask | [tools/desktop](../tools/desktop) |
| Checkout Make targets | [tools/checkout](../tools/checkout) |
| Release archives and verification | [tools/release](../tools/release) |

[Desktop startup](../cmd/bothy-desktop/main.go) wires the shared client to Fyne. In the desktop MVVM layout, views own widgets and dispatch callbacks on the UI thread. ViewModels own screen state, staged edits and refresh cancellation. Keep Fyne imports out of the ViewModels and the shared client.

### Build a client

Use [internal/app](../internal/app) from a Go frontend in this repository. See the [headless client tests](../tests/integration/app_test.go) for a working example.

- Open a config with `Project` or select a saved workspace with `Workspaces` and `Open`. Read typed service rows, metrics, logs and endpoints with `Inspect`. Stage switches with `OpenSelection`, then call `Save`.
- Render the fields from `Tools`. Pass the chosen ID and values to `Prepare`. Show the target, effective values and any `Plan.Confirmation()` warning before calling `Client.Run`. Use `Client.Transition` for confirmed lifecycle actions.
- Set `Client.Home` to the workspace home and `Client.Binary` to a trusted absolute path to the matching Bothy executable. Commands run in separate processes to isolate Kubernetes settings. Provide terminal streams for interactive tools. Other commands return a workspace or a bounded transcript. A dev worker can outlive its client.

## GitHub releases

Once CI passes on `main`, Release Please uses Conventional Commits to prepare the changelog and version. Check both in the release PR. After merge, CI verifies the tested source tree and publishes macOS and Linux archives for ARM64 and AMD64 with the manifest and checksums. Each archive contains `bothy` and [`LICENSE.md`](../LICENSE.md).

For manual tags, publish a candidate such as `v0.2.0-pre.1` first. The stable tag must match its repository, version and Git tree.

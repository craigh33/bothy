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
| Service health, metrics and terminal UI | [status](../internal/status), [tui](../internal/tui) |
| Checkout Make targets | [tools/checkout](../tools/checkout) |
| Release archives and verification | [tools/release](../tools/release) |

## GitHub releases

Once CI passes on `main`, Release Please uses Conventional Commits to prepare the changelog and version. Check both in the release PR. After merge, CI verifies the tested source tree and publishes macOS and Linux archives for ARM64 and AMD64 with the manifest and checksums. Each archive contains `bothy` and [`LICENSE.md`](../LICENSE.md).

For manual tags, publish a candidate such as `v0.2.0-pre.1` first. The stable tag must match its repository, version and Git tree.

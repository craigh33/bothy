# Contributing to Bothy

For help setting up an application, start with the [user docs](docs/README.md). To change Bothy, work from a checkout of this repository with Go 1.23 or newer and Make.

## Make a change

1. Start a focused branch from `main`. For a bug, include a small reproducer or failing test.
2. Build the CLI with `go build -o ./bothy ./cmd` and run `./bothy version`. Use `./bothy` when testing your changes so you exercise the local build.
3. Follow the [package guide](docs/development.md#package-guide) and the [Google Go Style Guide](https://google.github.io/styleguide/go/guide). Keep unit tests beside their source. Put tool and cluster tests under `tests/integration` with the `integration` build tag.
4. Run `gofmt` on changed Go files, `make test`, `go vet -tags integration ./...` and `make lint`. For runtime changes, follow the [integration instructions](docs/development.md#build-and-test) with disposable state and a dedicated cluster.

## Lint locally

Install `golangci-lint` v2.16.0, the version used by [CI](.github/workflows/test.yaml). Use a checkout with full history. `make lint` checks the main module and integration tests for findings introduced since the fixed baseline in the [Makefile](Makefile). `make lint-full` reports all findings, including existing ones.

The example apps have separate Go modules. Run `make lint-examples` with `pkg-config` and the libvips development files installed to check all three.

## Update the docs

- Give each task a starting point in the [docs index](docs/README.md). Keep the main README to installation, first run and links.
- Show a working example, the directory to run it from, what success looks like and how to stop it. Keep runnable files under [examples](examples).
- Document new keys and defaults in [project settings](docs/projects.md). Put flag details in CLI help and everyday combinations in the [command guide](docs/cli.md).
- Update the [agent skill](.agents/skills/bothy/SKILL.md) when the steps an agent should take change. Link to the existing reference for details.

## Open a pull request

Use a [Conventional Commit](https://www.conventionalcommits.org/en/v1.0.0/) title. Describe the behaviour change and how you verified it. Check the diff for credentials, local settings, generated manifests and database dumps. Wait for CI to pass before merging.

Bothy uses the [Apache License 2.0](LICENSE.md).

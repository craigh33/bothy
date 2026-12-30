# Contributing to Bothy

For help setting up an application, start with the [user docs](docs/README.md). To change Bothy, work from a checkout of this repository with Go 1.26 or newer and Make. The CLI requires Go 1.24. The function example in `make test` requires Go 1.26.

## Make a change

1. Start a focused branch from `main`. For a bug, include a small reproducer or failing test.
2. Build the CLI with `go build -o ./bothy ./cmd` and run `./bothy version`. Use `./bothy` when testing your changes so you exercise the local build.
3. Follow the [package guide](docs/development/contributing.md#package-guide) and the [Google Go Style Guide](https://google.github.io/styleguide/go/guide). Keep unit tests beside their source. Put tool and cluster tests under `tests/integration` with the `integration` build tag.
4. Run `gofmt` on changed Go files, `make test`, `go vet -tags integration ./...` and `make lint`. For runtime changes, follow the [integration instructions](docs/development/contributing.md#build-and-test) with disposable state and a dedicated cluster.

## Lint locally

Install `golangci-lint` v2.16.0, the version used by [CI](.github/workflows/test.yaml). `make lint` checks the entire main module, including integration tests. `make lint-full` is an alias for the same check.

The example apps have separate Go modules. Run `make lint-examples` with `pkg-config` and the libvips development files installed to check all three.

## AI-assisted contributions

Bothy uses AI tools during development. If you use one, describe its contribution and what you verified in the pull request. Review the diff, test the result and make sure you can contribute it under the project licence. Keep credentials, private code and customer data out of prompts and tool output. See [agent permissions](docs/guides/agents.md#permissions-and-data) before giving a tool workspace access.

## Update the docs

- Give each task a starting point in the [docs index](docs/README.md). Keep the main README to installation, first run and links.
- Show a working example, the directory to run it from, what success looks like and how to stop it. Keep runnable files under [examples](examples).
- Document new keys and defaults in [project settings](docs/reference/projects.md). Put flag details in CLI help and everyday combinations in the [command guide](docs/reference/cli.md).
- Update the [agent skill](.agents/skills/bothy/SKILL.md) when the steps an agent should take change. Link to the existing reference for details.
- Write examples as complete commands such as `bothy logs api --tail 50`. CI checks their command and flag names against the CLI bundled with Desktop. To check another build, set `BOTHY_TEST_CLI` to its absolute path and run `go test -count=1 -tags integration ./tests/integration -run '^TestDocumentedCommands$'`.
- When the [Homebrew version](Formula/bothy.rb) changes, update the quick start, release links and feature notes in the guides and skill.

## Open a pull request

Use a [Conventional Commit](https://www.conventionalcommits.org/en/v1.0.0/) title. Describe the behaviour change and how you verified it. Check the diff for credentials, local settings, generated manifests and database dumps. Wait for CI to pass before merging.

Bothy uses the [Apache License 2.0](LICENSE.md).

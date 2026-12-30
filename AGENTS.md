# Working on Bothy

- Read the [package guide](docs/development/contributing.md#package-guide). Keep `cmd/main.go` limited to process startup. Put implementation in the package that owns the behaviour.
- Follow the [Google Go Style Guide](https://google.github.io/styleguide/go/guide). Use concrete types by default, define small interfaces at the caller and keep package dependencies one-way. Run `gofmt` on changed Go files.
- Pair desktop features under `internal/desktop/view/<feature>` and `internal/desktop/viewmodel/<feature>`. Keep Fyne out of view models. Run `make desktop-lint desktop-test desktop-package` for desktop changes.
- Keep unit tests beside their source. Run `make generate-mocks` after changing a mocked interface. Keep `tests/mocks` generated and untracked. Put tool and cluster tests in `tests/integration` behind the `integration` build tag. Use temporary state, an isolated kubeconfig and a disposable cluster. Never run cleanup against a shared cluster.
- Preserve workspace ownership checks, saved JSON, CLI flags and configuration paths. Keep credentials, local overrides and generated files out of Git.
- Run `make test`, `make lint`, `go vet -tags integration ./...` and `go build -o ./bothy ./cmd`. Follow the [integration instructions](docs/development/contributing.md#build-and-test) for runtime changes.
- Follow the [documentation guide](CONTRIBUTING.md#update-the-docs) when changing commands, configuration or examples. Keep the README short.
- Use a focused branch and a Conventional Commit title. Wait for the PR checks to pass before merging.

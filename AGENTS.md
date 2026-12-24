# Working on Bothy

- Read the [package guide](docs/development.md#package-guide). Keep `cmd/main.go` limited to process startup. Put implementation in the package that owns the behaviour.
- Follow the [Google Go Style Guide](https://google.github.io/styleguide/go/guide). Use concrete types by default, define small interfaces at the caller and keep package dependencies one-way. Run `gofmt` on changed Go files.
- Keep unit tests beside their source. Put tool and cluster tests in `tests/integration` behind the `integration` build tag. Use temporary state, an isolated kubeconfig and a disposable cluster. Never run cleanup against a shared cluster.
- Preserve workspace ownership checks, saved JSON, CLI flags and configuration paths. Keep credentials, local overrides and generated files out of Git.
- Run `make test`, `go vet -tags integration ./...` and `go build -o ./bothy ./cmd`. Follow the [integration instructions](docs/development.md#build-and-test) for runtime changes.
- Update [project settings](docs/projects.md) and the relevant example when configuration changes. Keep the README short.
- Use a focused branch and a Conventional Commit title. Wait for the PR checks to pass before merging.

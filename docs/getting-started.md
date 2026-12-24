# Getting started

The [quick start](../README.md#quick-start) uses Homebrew and Docker with Kind. Start Docker before running `bothy up`. Bothy can also use Apple Container.

## Apple Container

On Apple silicon with macOS 26+ and Apple Container 1.7.1+, run `container system start`. Bothy detects the running system. Select it explicitly with `bothy up --runtime apple`, or use `--runtime kind` for Docker.

## Install with Go

Install Go 1.23+, kubectl, Kustomize and Skaffold 2.25. For Docker, install Kind too.

```sh
go install github.com/craigh33/bothy@latest
export PATH="$(go env GOPATH)/bin:$PATH"
```

For the development build, use `go install github.com/craigh33/bothy@main` or `brew install --HEAD craigh33/bothy/bothy` after adding the tap.

## Start a project

Choose one starting point in a directory without a `bothy.yaml`.

| Starting point | Command |
| --- | --- |
| Dockerfile here or in each service directory | `bothy init` |
| Published container | `bothy init --image nginx:stable-alpine --port 80` |
| [Connect one app](dev-config.md#connect-an-application-to-a-service) to a database and broker | `bothy init --connect mysql,rabbitmq` |
| Start dependencies without supplying credentials to the app | `bothy init --addons mysql,rabbitmq` |
| [Supported Compose file](dev-config.md#compose-import) | `bothy init --compose compose.yaml` |

With no options, `init` reads numeric `EXPOSE` ports from Dockerfiles and falls back to Nginx if it finds none. Review the generated `bothy.yaml` before running `bothy doctor` and `bothy up`. Only run trusted projects. Local builds can execute commands on your machine.

Use `bothy ports` to find your app. If a port is busy, Bothy picks an available one. Run `bothy dev` for automatic rebuilds and press Ctrl-C to stop watching. Run `bothy down` to stop the workspace.

## Work across repositories

Commit `bothy.yaml` with the project. Paths are relative to that file. In this example, replace the image names with your own. A teammate working on `web` only needs the `web` checkout.

```yaml
name: shop
projects:
  api:
    image: ghcr.io/acme/api:1.2.0
    context: ../api
    port: 8080
  web:
    context: ./web
    port: 3000
  worker:
    image: ghcr.io/acme/worker:1.2.0
profiles:
  frontend: [web, api]
  full: ["*"]
addons:
  postgres:
    databases: [shop]
```

Run `bothy up --profile frontend` to build `web` and start the published API. When you need to edit the API, check it out at `../api` and run `bothy dev api`. Use [repository discovery](dev-config.md#repository-discovery) to find or clone missing checkouts.

| Task | Command |
| --- | --- |
| Remember a local build for the next launch | `bothy use local api` |
| Switch back to a published image | `bothy use published api` |
| Follow the project configuration again | `bothy use default api` |
| Open the project database | `bothy db connect shop` |
| List workspaces from any directory | `bothy list` |
| Start a [separate environment](dev-config.md#named-environments) | `bothy up -e preview` |

## Inspect services

In `bothy ui`, use the arrow keys to select a service. Press `l` for logs, `s` for a shell, `r` to restart or `d` to connect to a database. Use `b` for a local build or `p` for a published image on the next launch. Press `q` to quit.

In a terminal, try `bothy status`, `bothy logs api`, `bothy shell api` or `bothy restart api`. See [service addresses and diagnostics](dev-config.md#finding-running-services) for stable hostnames, warning events and previous logs.

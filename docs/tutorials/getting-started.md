# Use Bothy in your project

[All docs](../README.md)

Start in **your application repository**. Most projects need just one new file, `.bothy/bothy.yaml`. Bothy generates the Kubernetes resources and Skaffold configuration. You can keep your existing CI and deployment files.

[Configure your own project](#configure-your-own-project) · [Try the welcome API](#run-the-welcome-api) · [Use Helm or Kustomize](../guides/manifests.md)

## Install

On macOS or Linux, Homebrew installs Bothy, the Docker CLI, Buildx, Compose, [Helm 3](../guides/manifests.md#helm), Kind, kubectl, Kustomize and Skaffold.

```sh
brew tap craigh33/bothy https://github.com/craigh33/bothy
brew install craigh33/bothy/bothy
bothy version
```

The [Homebrew formula](../../Formula/bothy.rb) installs [v0.8.0](https://github.com/craigh33/bothy/blob/v0.8.0/docs/getting-started.md). Start a Docker-compatible engine for the default Kind setup or use [Apple Container](#apple-container). Bothy leaves the engine and Docker configuration to you. Run `bothy doctor` in your project to check for optional tools such as the AWS CLI or kubeseal. The [welcome API](#run-the-welcome-api) works with this release.

These guides follow `main`. For [existing clusters](../reference/providers.md), [service switches and config watching](../reference/cli.md#watch-service-changes), [Google and Azure emulators](../guides/cloud-services.md) or the [agent skill](../guides/agents.md), [build from source](#install-with-go). Check `bothy --help` and `bothy up --help` for the commands and flags in your build.

### Apple Container

On Apple silicon with macOS 26+ and Apple Container 1.7.1+, run `container system start`. Bothy detects the running system. Select it explicitly with `bothy up --runtime apple`, or use `--runtime kind` for Docker.

### Install with Go

Install Go 1.24+, kubectl, Kustomize and Skaffold 2.25. For the default Docker setup, install Kind too. Build from the repository root to install the CLI as `bothy`.

```sh
git clone https://github.com/craigh33/bothy.git
cd bothy
make install-cli
export PATH="$(go env GOPATH)/bin:$PATH"
bothy version
```

If you set `GOBIN`, add that directory to `PATH` instead. To build without installing, run `go build -o ./bothy ./cmd`. For Homebrew’s development build, use `brew install --HEAD craigh33/bothy/bothy` after adding the tap.

## Configure your own project

Start in the directory you want teammates to run Bothy from. If the repository already contains `.bothy/bothy.yaml` or `bothy.yaml`, [run it directly](../reference/cli.md#start-and-check). Otherwise, choose one starting point.

| What you have | Command |
| --- | --- |
| A Dockerfile in the root or one in each immediate service directory | `bothy init` |
| One API that reads standard PostgreSQL client variables | `bothy init --connect postgres` |
| Several services sharing a database, with credentials assigned per service later | `bothy init --addons postgres` |
| A published image and no source checkout | `bothy init --image nginx:stable-alpine --port 80` |
| A [supported Compose file](../reference/dev-config.md#compose-import) | `bothy init --compose compose.yaml` |

Check the generated file. If no Dockerfile was found, `init` falls back to an Nginx example. For your own app, set `context` and `dockerfile` as shown below. Set `port` to the port the process actually listens on. A root Dockerfile takes precedence over service directories. Without a numeric `EXPOSE`, set `port` yourself or pass `--port 8080` to `init` for a single app listening on 8080.

### Run a single service

For an app built with `docker build .` that listens on `0.0.0.0:8080`, the complete setup can be this small.

```yaml
# .bothy/bothy.yaml
name: shop
projects:
  api:
    context: .
    port: 8080
```

Start the API from the project root.

```sh
bothy doctor
bothy up
bothy status
bothy ports
```

Wait for `api` to be ready. Try a known endpoint using the address printed for `api:8080`. If your server binds only to `127.0.0.1` inside the container, configure it to listen on all container interfaces. Use `bothy dev api` to rebuild on changes. Press Ctrl-C to stop watching and `bothy down` to stop the workspace.

Commit `.bothy/bothy.yaml`, `.bothy/.gitignore` and the Dockerfile. Keep `.bothy/bothy.local.yaml` ignored for [personal overrides](../reference/projects.md#files-and-overrides). Keep credentials out of both files.

### Choose the build context

The build context is the last argument to `docker build`. It controls which files the builder can read. Resolve `context` from the project root and `dockerfile` from that context. Paths in `COPY` start there, even when the Dockerfile lives in another directory.

| From the project root | Project fields |
| --- | --- |
| `docker build .` | `context: .` |
| `docker build ./api` | `context: ./api` |
| `docker build -f services/api/Dockerfile .` | `context: .` and `dockerfile: services/api/Dockerfile` |
| `docker build ../payments` | `context: ../payments` |

### Share code across services

For a monorepo where the API copies a shared library, use the repository root as its context. Keep local secrets and build output out of that context with `.dockerignore`. For example, with `services/api/Dockerfile`, `shared/` and `web/Dockerfile` in one repository, use the following layout.

```yaml
name: shop
profiles: {frontend: [web, api]}
projects:
  api:
    context: .
    dockerfile: services/api/Dockerfile
    port: 8080
    connect: [postgres]
    env: {PGDATABASE: shop}
  web:
    context: ./web
    port: 3000
    env: {API_URL: "http://api:8080"}
addons:
  postgres:
    databases: [shop]
    ports: []
```

The API can read `PGHOST`, `PGPORT`, `PGUSER`, `PGPASSWORD` and `PGDATABASE`. Your code must use them. The web **server** can call `http://api:8080` inside the cluster. JavaScript running in your browser needs a host address from `bothy ports` or [the HTTP proxy](../reference/dev-config.md#finding-running-services).

Use `bothy render` to inspect the manifests before launching. Run `bothy doctor`, then `bothy up`. Check `bothy status` for `web`, `api` and `postgres`. The empty `ports` list keeps the database off your host. To work on the API alone, [switch off the web app during development](../reference/cli.md#watch-service-changes).

## Work across repositories

Suppose the web app contains `.bothy/bothy.yaml` and the API lives in a sibling checkout. Keep the web app’s `context: .`. Give the API both a published image and a local path. Replace the example image with one your team publishes.

```yaml
name: shop
projects:
  web: {context: ., port: 3000}
  api: {image: ghcr.io/acme/api:1.2.0, context: ../api, port: 8080}
```

`bothy up` builds the web app and pulls the API. Frontend developers can skip cloning the API. To edit it, check out `../api` and run `bothy dev api`. Run `bothy use local api` to remember that choice, or `bothy use default api` to follow the file again. [Repository discovery](../reference/dev-config.md#repository-discovery) can clone the sibling when you configure `repo`.

## Run the welcome API

The [example](../../examples/welcome) builds a Go HTTP server from source. Its `POST /welcome` endpoint sends a message to a local Mailpit inbox. You only need Bothy and the tools above. The container builds the Go code.

[Clone Bothy](https://github.com/craigh33/bothy) if needed with `git clone https://github.com/craigh33/bothy.git`. Start at the root of the Bothy checkout.

```sh
cd examples/welcome
bothy doctor
bothy up
bothy ports
```

The example includes its configuration. Skip `bothy init`. `doctor` checks the build context and runtime. `up` creates or reuses a local cluster, starts Mailpit, builds the API and forwards the ports.

```text
welcome/
├── bothy.yaml
└── api/
    ├── Dockerfile
    ├── go.mod
    └── main.go
```

Here is the complete [bothy.yaml](../../examples/welcome/bothy.yaml).

```yaml
name: welcome
projects:
  api:
    context: ./api
    port: 8080
    connect: [mailpit]
```

- `name` identifies this workspace in `bothy list`. `api` is the name you pass to `bothy logs api`.
- `context: ./api` gives the builder the files in `welcome/api/`. It finds `api/Dockerfile` there. The Dockerfile’s `COPY go.mod main.go ./` reads the files beside it.
- `port: 8080` forwards the server’s container port to your machine. The [server](../../examples/welcome/api/main.go) listens on `:8080` so traffic can reach it.
- `connect: [mailpit]` starts the inbox and sets `SMTP_HOST=mailpit` and `SMTP_PORT=1025` in the API container. The app uses those variables to send mail. Your browser uses a different port to read it.

### Send a message

Look for `api:8080` and `mailpit:8025` in `bothy ports`. Use the addresses it printed if the preferred ports were busy.

```sh
curl -fsS -X POST http://127.0.0.1:8080/welcome
```

Expect `Sent welcome email`. Open [the local inbox](http://127.0.0.1:8025) and look for **Welcome to Bothy**. If the request fails, run `bothy status` followed by `bothy logs api --follow=false`.

### Change the code

Run `bothy dev api` in the example directory. Leave it running. In `api/main.go`, change the subject from `Welcome to Bothy` to `Hello from my laptop` and save. After the rebuild finishes, repeat the POST in a second terminal and check the new subject in Mailpit.

Press Ctrl-C to end the watch, then run `bothy down` to stop the workspace. Mailpit is disposable. Database add-ons with persistent volumes keep their data.

## Inspect services

Run `bothy ui` and select `api`. Press `l` to see the welcome email log, `e` for Kubernetes events or `m` for CPU and memory. Press `w` to switch workspaces or `q` to quit. See [inspect a running service](../guides/observability.md) to investigate a failure or add Grafana to the example.

[Documentation](../README.md) · [Command guide](../reference/cli.md) · [Project settings](../reference/projects.md)

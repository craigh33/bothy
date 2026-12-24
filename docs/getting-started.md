# Use Bothy in your project

If your app already builds from a Dockerfile, add **one file**, `bothy.yaml`, at the root of your repository. Commit it with the Dockerfile. Bothy generates the local Kubernetes resources and Skaffold configuration. You can keep your existing CI and deployment files.

New to Bothy? Run the [welcome API](#run-the-welcome-api) first. Already have an app? [Configure your own project](#configure-your-own-project) or [use existing manifests](manifests.md#kustomize). If you have a Helm chart, [point Bothy at the chart and values files](manifests.md#helm).

## Install

On macOS or Linux, follow the [Homebrew instructions](../README.md#quick-start) and start Docker. Homebrew installs Kind, kubectl, Kustomize and Skaffold with Bothy.

## Apple Container

On Apple silicon with macOS 26+ and Apple Container 1.7.1+, run `container system start`. Bothy detects the running system. Select it explicitly with `bothy up --runtime apple`, or use `--runtime kind` for Docker.

## Install with Go

Install Go 1.23+, kubectl, Kustomize and Skaffold 2.25. For Docker, install Kind too. Build from the repository root to install the CLI as `bothy`.

```sh
git clone https://github.com/craigh33/bothy.git
cd bothy
make install-cli
export PATH="$(go env GOPATH)/bin:$PATH"
bothy version
```

If you set `GOBIN`, add that directory to `PATH` instead. To build without installing, run `go build -o ./bothy ./cmd`. For Homebrew’s development build, use `brew install --HEAD craigh33/bothy/bothy` after adding the tap.

## Run the welcome API

The [example](../examples/welcome) builds a Go HTTP server from source. Its `POST /welcome` endpoint sends a message to a local Mailpit inbox. You only need Bothy and the tools above. The container builds the Go code.

```sh
git clone https://github.com/craigh33/bothy.git
cd bothy/examples/welcome
bothy doctor
bothy up
bothy ports
```

Skip the clone if you already have the checkout. The example includes its configuration, so skip `bothy init` too. `doctor` checks the build context and runtime. `up` creates or reuses a local cluster, starts Mailpit, builds the API and forwards the ports.

```text
welcome/
├── bothy.yaml
└── api/
    ├── Dockerfile
    ├── go.mod
    └── main.go
```

Here is the complete [bothy.yaml](../examples/welcome/bothy.yaml).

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
- `port: 8080` forwards the server’s container port to your machine. The [server](../examples/welcome/api/main.go) listens on `:8080` so traffic can reach it.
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

## Configure your own project

Start in the directory you want teammates to run Bothy from. Choose **one** command if you do not have `bothy.yaml` yet.

| What you have | Command |
| --- | --- |
| A Dockerfile in the root or one in each immediate service directory | `bothy init` |
| One API that reads standard PostgreSQL client variables | `bothy init --connect postgres` |
| Several services sharing a database, with credentials assigned per service later | `bothy init --addons postgres` |
| A published image and no source checkout | `bothy init --image nginx:stable-alpine --port 80` |
| A [supported Compose file](dev-config.md#compose-import) | `bothy init --compose compose.yaml` |

Check the generated file. If no Dockerfile was found, `init` falls back to an Nginx example. For your own app, set `context` and `dockerfile` as shown below. Set `port` to the port the process actually listens on. Without a numeric `EXPOSE`, Bothy cannot infer it.

### Choose the build context

Think of the last argument to `docker build`. It controls which files the builder can read. Paths in `COPY` start there, even when the Dockerfile lives in another directory.

| From the directory containing `bothy.yaml` | Project fields |
| --- | --- |
| `docker build .` | `context: .` |
| `docker build ./api` | `context: ./api` |
| `docker build -f services/api/Dockerfile .` | `context: .` and `dockerfile: services/api/Dockerfile` |
| `docker build ../payments` | `context: ../payments` |

For a monorepo where the API copies a shared library, use the repository root as its context. Keep local secrets and build output out of that context with `.dockerignore`. For example, with `services/api/Dockerfile`, `shared/` and `web/Dockerfile` in one repository, use the following layout.

```yaml
name: shop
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

The API can read `PGHOST`, `PGPORT`, `PGUSER`, `PGPASSWORD` and `PGDATABASE`. Your code must use them. The web **server** can call `http://api:8080` inside the cluster. JavaScript running in your browser needs a host address from `bothy ports` or [the HTTP proxy](dev-config.md#finding-running-services).

Review `bothy render` to see the generated application manifests before launching. Run `bothy doctor`, then `bothy up`. Commit `bothy.yaml` and any Dockerfiles the build needs. Add `bothy.local.yaml` to your repository’s `.gitignore` for [personal overrides](projects.md#files-and-overrides). Never commit credentials.

## Work across repositories

Suppose the web app contains `bothy.yaml` and the API lives in a sibling checkout. Keep the web app’s `context: .`. Give the API both a published image and a local path. Replace the example image with one your team publishes.

```yaml
name: shop
projects:
  web: {context: ., port: 3000}
  api: {image: ghcr.io/acme/api:1.2.0, context: ../api, port: 8080}
```

`bothy up` builds the web app and pulls the API. Frontend developers can skip cloning the API. To edit it, check out `../api` and run `bothy dev api`. Run `bothy use local api` to remember that choice, or `bothy use default api` to follow the file again. [Repository discovery](dev-config.md#repository-discovery) can clone the sibling when you configure `repo`.

## Inspect services

Run `bothy ui` and select `api`. Press `l` to see the welcome email log, `e` for Kubernetes events or `m` for CPU and memory. Press `w` to switch workspaces or `q` to quit. See [inspect a running service](observability.md) to investigate a failure or add Grafana to the example.

[Project settings](projects.md) · [Helm and Kustomize](manifests.md) · [Operations](dev-config.md)

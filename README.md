<p align="center">
  <img
    src="docs/images/readme-header.jpg"
    alt="Bothy — a stone shelter overlooking a Scottish loch at sunset"
    width="100%"
  />
</p>

<p align="center">
  <a href="https://github.com/craigh33/bothy/releases/latest"><img alt="Latest stable release" height="24" src="https://img.shields.io/badge/release-latest-0e7774?style=for-the-badge&amp;logo=github&amp;logoColor=white&amp;labelColor=10364a" /></a>
  <a href="#run-your-first-container"><img alt="Get started with Kind" height="24" src="https://img.shields.io/badge/Kubernetes-Kind-087c9b?style=for-the-badge&amp;logo=kubernetes&amp;logoColor=white&amp;labelColor=10364a" /></a>
  <a href="#apple-container"><img alt="Get started with Apple Container" height="24" src="https://img.shields.io/badge/Apple-Container-516472?style=for-the-badge&amp;logo=apple&amp;logoColor=white&amp;labelColor=10364a" /></a>
  <a href="docs/dev-config.md"><img alt="Configuration reference for dev.yaml" height="24" src="https://img.shields.io/badge/config-dev.yaml-b64e17?style=for-the-badge&amp;logo=yaml&amp;logoColor=white&amp;labelColor=10364a" /></a>
  <a href="examples/stack.yaml"><img alt="Example development stack" height="24" src="https://img.shields.io/badge/example-stack-0e7774?style=for-the-badge&amp;logo=docker&amp;logoColor=white&amp;labelColor=10364a" /></a>
</p>

# Bothy

> He saw a bothy of wicker woof<br>With bracken and heather for its roof, …

— John Campbell Shairp, [*Glen Desseray*](https://upload.wikimedia.org/wikipedia/commons/b/be/Glen_Desseray_and_other_poems%2C_lyrical_and_elegaic_%28IA_glendesserayothe00shai%29.pdf#page=73), Canto III (Macmillan, 1888), p. 41

In the Scottish hills, a bothy is a simple shelter where walkers can get out of the rain and spend the night. We chose the name because Bothy brings your code and the services it depends on under one roof.

Run a collection of containers in a local Kubernetes cluster. Use published images for the services you depend on and build the one you’re changing from its Dockerfile. Skaffold watches local source, rebuilds the image and forwards the ports you choose.

## Run your first container

Install the [stable release](https://github.com/craigh33/bothy/releases/latest) on macOS or Linux with Homebrew.

```sh
brew tap craigh33/bothy https://github.com/craigh33/bothy
brew install craigh33/bothy/bothy
```

Alternatively, build from source with Go 1.23+, kubectl, Kustomize and Skaffold 2.25.

```sh
go install github.com/craigh33/bothy@latest
export PATH="$(go env GOPATH)/bin:$PATH"
```

For unreleased features, use `go install github.com/craigh33/bothy@main` or `brew install --HEAD craigh33/bothy/bothy`.

Start Docker with Kind installed or [Apple Container](#apple-container). Then run these commands in your project directory.

```sh
bothy init
bothy up
bothy ports
```

`init` looks for a Dockerfile here or in immediate subdirectories and reads numeric `EXPOSE` ports. In an empty directory it creates an Nginx example. You can also start with `bothy init --image nginx:stable-alpine --port 80`. Review the generated `bothy.yaml` before launching.

Open the printed address. Run `bothy ui` to see readiness, ports and logs. Use `bothy dev` to watch local files in the foreground. Stop the watch with Ctrl-C. `bothy down` stops the workspace and keeps database volumes and secrets.

Already using Compose? Try `bothy init --compose compose.yaml`. See [supported Compose settings](docs/dev-config.md#compose-import).

## Work across repositories

Commit `bothy.yaml` with the project. Paths are relative to that file. A published image lets teammates run a service without checking out its source.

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

```sh
bothy doctor                     # check the configuration, runtime and tools
bothy discover                   # find Dockerfiles in this checkout and sibling repos
bothy up --profile frontend       # start the web app and published API
bothy dev api                     # build and watch the API and source-only services
bothy use local api               # remember this choice for future launches
bothy use published api           # go back to the image
bothy use default api             # follow the YAML again
bothy list                        # list known workspaces
```

Use `bothy status`, `bothy logs api`, `bothy shell api` and `bothy restart api` to inspect services. Run `bothy db connect shop` or `bothy db snapshot shop --output shop.pgc` for PostgreSQL.

In `bothy ui`, select a service with the arrow keys. Press `l` for logs, `s` for a shell or `r` to restart. Press `b` to build locally or `p` to use a published image on the next launch. Press `q` to quit.

Each config path gets its own namespace, including separate Git worktrees. Bothy shares a local cluster and picks an available loopback port if the requested one is busy. Use `bothy up --cluster demo` for a separate cluster. See [workspace settings](docs/dev-config.md#cli-workspaces) for overrides and runtime selection.

`bothy list` shows how many services are ready. Use `bothy ports -w shop --json` from any directory. When names collide, use the workspace ID in place of `shop`. Press `d` on PostgreSQL in `bothy ui` to open psql.

Add `repo: https://github.com/acme/api.git` under `api` to enable `bothy discover api --clone`. For a stable address, set `httpPort: 8080` alongside `port: 8080`, run `bothy up` and start `bothy proxy`. Visit `http://api.shop.localhost:8888` or `http://api.shop.<id>.localhost:8888`. See [repository discovery](docs/dev-config.md#repository-discovery) and [service addresses](docs/dev-config.md#finding-running-services).

### Choose services on main

With the development build, run `bothy addons` to see what's available. In a new project, try `bothy init --addons mysql,rabbitmq`, then `bothy up`. Run `bothy status` to check readiness, restarts and host ports. See [service settings](docs/dev-config.md#managed-services) for PostGIS, Kafka and database credentials.

### Try a second environment on main

In the development build, start another copy of the same checkout with its own database, ports and service choices.

```sh
bothy up -e preview
bothy list
bothy ports -w shop@preview
bothy down -w shop@preview
```

See [named environments](docs/dev-config.md#named-environments) for port repair and [PostgreSQL snapshots](docs/dev-config.md#postgresql-snapshots) for copying data into a preview.

## Run from the Bothy checkout

The Make targets use the same Go code as the CLI. Install Go 1.23+, Make, kubectl, Kustomize, Skaffold 2.25 and Kind. On macOS, `make install` installs the tools with Homebrew and builds Bothy.

```sh
make dev-config
make render
make setup
make dev
```

Open [localhost:8080](http://localhost:8080) for the example Nginx site. Stop the watch with Ctrl-C. `make run` deploys once and leaves workloads running. `make delete-cluster` deletes the selected cluster and its volumes.

## Bring your own stack

Edit `dev.yaml`. Each key under `projects` becomes a Kubernetes workload name. A worker can omit `ports`. A service can expose several ports and choose which ones to forward.

```yaml
projects:
  cache:
    deploy: true
    image: valkey/valkey:8-alpine
    ports: [{port: 6379, localPort: 6380}]
  site:
    deploy: true
    build: true
    context: examples/site
    ports: [{port: 80, localPort: 8080}]
```

Paths are relative to this checkout. Set `context: ../my-app` to watch a sibling repository. Change service selection or settings between watch sessions. To use an alternative config, pass `DEV_CONFIG=path/to/stack.yaml` to both setup and dev.

| Example | What it runs |
| --- | --- |
| [Default](dev.yaml.example) | One published web server |
| [Two services and a job](examples/smoke.yaml) | A published image, a local Dockerfile and a prerequisite Job |
| [Go with libvips](examples/cgo.yaml) | A CGO service that reports the version of its linked C library |
| [Existing manifests](examples/overlay.yaml) | A portless worker from a Kubernetes base and a local Kustomize overlay |
| [Development stack](examples/stack.yaml) | A web server, SQL migration and Lambda with PostgreSQL, Valkey, Unleash, MiniStack and Grafana |

## Apple Container

On Apple silicon with macOS 26+ and Apple Container 1.7.1+, start the runtime with `container system start`. Run `bothy up --runtime apple` in your project or use Make from the Bothy checkout.

```sh
container system start
make setup CLUSTER=apple
make dev
```

Bothy remembers the backend and cluster name. Cluster credentials live under `.bothy/` in the checkout. To inspect the default Apple cluster, run `kubectl --kubeconfig .bothy/apple-bothy.kubeconfig -n bothy get pods`. The equivalent Kind file is `.bothy/kind-bothy.kubeconfig`.

`make setup` reuses the named cluster and applies selected infrastructure. Set `CLUSTER_NAME` to give a second stack its own cluster. Set `K8S_NAMESPACE` consistently across commands to choose a namespace. The Apple node defaults to 4 GB. For the full example, use `APPLE_CLUSTER_MEMORY=8g` at cluster creation.

Native builds push to [Zot](https://zotregistry.dev) at `127.0.0.1:5526`. The selected nodes pull images directly from Zot. Its cache lives in `~/Library/Caches/Bothy/registry` and keeps the five most recently pushed tags per image plus all tags pushed in the last hour.

Run `make disk-usage` to check the selected nodes, registry, image cache and native builder against a combined 60 GB budget. The report also shows shared Apple image storage, free disk space and PostgreSQL writes when available.

See the [configuration and operations reference](docs/dev-config.md) for builders, jobs, secrets, database restores, Lambda artifacts, event sources and telemetry.

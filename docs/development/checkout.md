# Run the examples from a Bothy checkout

[All docs](../README.md)

The Make targets run Bothy’s Go code from the root of this repository. They read `configs/dev.yaml`. To run an application from its own repository with `bothy.yaml`, use the [CLI guide](../tutorials/getting-started.md).

`make dev-config` copies the [template](../../configs/dev.yaml.example) to the ignored `configs/dev.yaml` on first use. Existing checkouts can move `dev.yaml` into `configs/`. Bothy still reads the root file when the new one is absent. Paths inside either file start at the checkout root.

Set `deploy: true` to enable a project and `build: true` to build it. Use `make build` for a build only, or `make dev DEV_FLAGS=--published` to use published images for all projects. The CLI’s `repo` and `connect` settings for image presets belong in `bothy.yaml`.

Install Go 1.24+, Make, kubectl, Kustomize, Skaffold 2.25 and Kind. On macOS, `make install` uses the [Brewfile](../../configs/Brewfile) to install the tools and build Bothy.

```sh
make dev-config
make render
make setup
make dev
```

Open [localhost:8080](http://localhost:8080) for the default Nginx site. Press Ctrl-C to stop watching. Use `make run` to deploy once. **`make delete-cluster` deletes the selected cluster and its volumes.**

## Choose an example

Paths in the [checkout examples](../../examples/checkout) start at the repository root. Make still accepts `DEV_CONFIG=examples/<name>.yaml` for the four examples. Your own file at the old path takes precedence.

| Example | What it runs |
| --- | --- |
| [Default](../../configs/dev.yaml.example) | One published web server |
| [Two services and a job](../../examples/checkout/smoke.yaml) | A published image, a local Dockerfile and a prerequisite Job |
| [Go with libvips](../../examples/checkout/cgo.yaml) | A CGO service that reports the version of its linked C library |
| [Existing manifests](../../examples/checkout/overlay.yaml) | A portless worker from a Kubernetes base and a local Kustomize overlay |
| [Development stack](../../examples/checkout/stack.yaml) | A web server, SQL migration and Lambda with PostgreSQL, Valkey, Unleash, MiniStack and Grafana |

Pass the same `DEV_CONFIG` to both commands when running the two-service example.

```sh
make setup DEV_CONFIG=examples/checkout/smoke.yaml
make dev DEV_CONFIG=examples/checkout/smoke.yaml
```

For your own stack, edit `configs/dev.yaml`. Each project key becomes the workload name. Set `context: ../my-app` for a sibling repository. Omit `ports` for a worker or set `ports: [{port: 6379, localPort: 6380}]` to reach a cache on a different host port. See [projects and jobs](../reference/projects.md#project-fields) for shared fields.

## Database targets

`make restore POSTGRES_DUMP=.local/demo.pgc POSTGRES_DATABASE=app` restores a custom-format archive into an existing local database. The restore replaces the objects listed in the dump in one transaction. Add `POST_RESTORE_SQL=.local/after.sql` for follow-up SQL. `make seed SEED_FILE=.local/seed.sql POSTGRES_DATABASE=app` applies your own seed file. `make api-keys` accepts the same arguments for applications that seed development keys with SQL.

## Cluster settings

`make setup` reuses a named cluster. Set `CLUSTER_NAME` for a separate cluster or `K8S_NAMESPACE` for a separate namespace. Use the same settings across commands.

With [Apple Container](../tutorials/getting-started.md#apple-container), run `make setup CLUSTER=apple` followed by `make dev`. Bothy remembers the backend and cluster name. The Apple node defaults to 4 GB. Set `APPLE_CLUSTER_MEMORY=8g` at creation for the full development stack.

The default checkout kubeconfigs are `.bothy/kind-bothy.kubeconfig` and `.bothy/apple-bothy.kubeconfig`. For example, run `kubectl --kubeconfig .bothy/apple-bothy.kubeconfig -n bothy get pods`. For the native registry, builder cache and `make disk-usage`, see [builds and disk usage](../reference/dev-config.md#builds-and-disk-usage).

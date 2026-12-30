# Configuration and operations

[All docs](../README.md)

Use the [command guide](cli.md) to start a workspace and [project settings](projects.md) to look up YAML fields.

- **Workspaces** · [Find services](#finding-running-services) · [Named environments](#named-environments) · [Sibling repositories](#repository-discovery)
- **Dependencies** · [Compose import](#compose-import) · [Connections](#connect-an-application-to-a-service) · [Managed services](#managed-services) · [Custom add-ons](#custom-add-ons)
- **Operations** · [Database snapshots](#postgresql-snapshots) · [Infrastructure](#infrastructure) · [Local AWS](#local-aws-and-lambda) · [Builds and disk usage](#builds-and-disk-usage)

## CLI workspaces

Bothy can [manage a local cluster or use an existing Kubernetes context](providers.md). It saves workspace settings, selected sources, managed kubeconfigs and generated files under `~/.local/share/bothy` or `BOTHY_HOME`. Keep that directory writable and private. For an existing cluster, keep the original kubeconfig available through cleanup.

`up` leaves workloads and loopback forwards running. Repeat it after a reboot or if a forward exits. `dev` owns its watch and forwards until Ctrl-C. `down` removes labelled Deployments, Jobs, DaemonSets and Services in this workspace and retains the cluster and Bothy’s own secrets and persistent volumes. It also [uninstalls Helm releases](../guides/manifests.md#release-lifecycle), which can remove chart-managed data. Custom overlays can create other resources, including cluster-wide objects. Use a dedicated cluster if they need isolation.

### Repository discovery

`bothy discover` checks local paths without downloading anything. To fetch a missing checkout, add `repo: https://github.com/acme/api.git` to the project and run `bothy discover api --clone`. Bothy clones into `../api` by default. Set `context` to choose another visible sibling directory. An optional `ref` selects a branch or tag. Use HTTPS or `ssh://git@host/path` with credentials managed by Git. Existing paths are left alone. Review the repository and build files before running `bothy dev api`.

### Finding running services

Use `bothy list --json` for workspace IDs, paths and live deployment counts. Select a saved workspace with `-w NAME` or `-w ID` instead of `-f`. For example, `bothy ports -w shop --json` prints addresses keyed by service and port. Stopped and unreachable workspaces have no readiness counts.

For a stable HTTP address, set `httpPort` to a forwarded TCP service port, run `bothy up` or `bothy dev` and leave `bothy proxy` running in another terminal. It listens on `127.0.0.1:8888` by default. Use `--port` to change it. For service `api` in workspace `shop`, visit `http://api.shop.localhost:8888`. When two copies are running, use `http://api.shop.<id>.localhost:8888` for each. Bookmark the ID address to keep it through rebuilds and port repairs. Bothy also routes the built-in Mailpit inbox, RabbitMQ management UI, Grafana (`lgtm`) and Unleash when enabled. Other add-on ports stay off the proxy. For clients without wildcard localhost resolution, use `curl --resolve api.shop.localhost:8888:127.0.0.1 http://api.shop.localhost:8888/`.

`bothy status` shows each service's source, ready replicas, restarts, current status and host ports. Add [`--metrics` for CPU and memory](../guides/observability.md#read-cpu-and-memory). Use `--json` in scripts or `--pods` for the Kubernetes listing. If a container keeps restarting, try `bothy events --warnings` and `bothy logs api --previous`. To print recent logs and exit, use `bothy logs api --tail 20 --follow=false`.

### Named environments

`bothy up -e preview` creates a second workspace from the current config. Each environment has its own namespace, volumes, credentials, ports, [service switches](cli.md#watch-service-changes) and source choices. Use `-e default` or omit `-e` for the original workspace. A profile groups projects within an environment. For example, `bothy disable web -e preview` excludes `web` from every profile in `preview` until you enable or reset it.

From any directory use `-w shop@preview` or the ID from `bothy list`. For services with `httpPort`, the proxy serves `api.shop.preview.localhost` and the worktree-specific ID address. If two worktrees share a name and environment, use their IDs.

`bothy list` flags missing configs and lost port forwards. Run `bothy ports -w shop@preview --repair` to reconnect failed forwards from `bothy up`. A busy port gets a new assignment. Healthy forwards and pods keep running. After deleting a worktree, `bothy down -w ID` can still stop its workloads and retain its data.

### Parallel checkouts

From each checkout, run `bothy up --runtime kind --cluster review` to use a dedicated local cluster. Each config path gets its own workspace ID, namespace, ports, generated credentials and volumes. Use `bothy list` to match IDs to paths, then `bothy down -w ID` to stop just one.

If a new checkout replaces a directory at the same path, Bothy blocks reuse of the old workspace. Use `bothy up -e fresh --runtime kind --cluster review` for separate data or restore the original directory. Older records start tracking the directory on their next launch. Editing `bothy.yaml` keeps the same workspace.

### PostgreSQL snapshots

Copy a known database state into a preview using the PostgreSQL add-on. Start both environments with the same database configured.

```sh
bothy db seed shop --input fixtures.sql
bothy db snapshot shop --name baseline
bothy db snapshots shop --json
bothy db restore shop -e preview --from shop --name baseline --replace
```

The positional argument is the database. `--from` selects the source workspace, and `-e` selects the destination environment. Restore replaces objects in the archive in a single transaction. Only seed or restore trusted data. Omit `--from` to restore a snapshot from the current workspace.

Named dumps stay under `BOTHY_HOME/stacks/<id>/snapshots/<database>` after `down`. Omit `--name` when taking a snapshot to generate a timestamped name. Existing snapshots are never overwritten. For portable dumps, use `bothy db snapshot shop --output shop.pgc` and `bothy db restore shop --input shop.pgc --replace`. Keep archives outside version control.

### Compose import

To keep your Compose files and inspect them directly, [review an existing Compose project](../guides/compose.md).

Run `bothy init --compose path/to/compose.yaml` from the directory where you want `.bothy/bothy.yaml`. The importer accepts literal images, local builds with an optional Dockerfile, short TCP port mappings, list-form entrypoints and commands, and string environment mappings. Review any environment values before committing. Bothy never reads your Compose `.env` file. It stops on unsupported settings such as interpolation, volumes, networks and `depends_on` before writing the config.

### Connect an application to a service

For a single project, `bothy init --connect postgres,redis` adds both services and their client settings. With several projects, put `connect` on each project or job that needs access. Only connect trusted images. The PostgreSQL and PostGIS users have administrative access to their local databases.

```yaml
projects:
  api:
    image: example/api:latest
    connect: [postgres, redis]
    env: {PGDATABASE: shop}
  web:
    image: nginx:stable-alpine
    port: 80
addons:
  postgres:
    databases: [shop]
    ports: []
```

The API can reach `postgres:5432` even with host forwarding disabled. The web server gets no database credentials. Bothy starts Redis when the API is selected. Explicit entries under `addons` start for every profile.

| Service | Variables supplied inside the container |
| --- | --- |
| `postgres`, `postgis` | `PGHOST`, `PGPORT`, `PGUSER`, `PGPASSWORD`. PostGIS also sets `PGDATABASE`. |
| `mysql` | `MYSQL_HOST`, `MYSQL_PORT`, `MYSQL_DATABASE`, `MYSQL_USER`, `MYSQL_PASSWORD` |
| [`mongodb`](#local-mongodb) | `MONGODB_URI` for the workspace’s `app` database |
| `rabbitmq` | `RABBITMQ_HOST`, `RABBITMQ_PORT`, `RABBITMQ_USER`, `RABBITMQ_PASSWORD` |
| `redis`, `valkey`, `mailpit` | `REDIS_HOST` and `REDIS_PORT`, `VALKEY_HOST` and `VALKEY_PORT`, or `SMTP_HOST` and `SMTP_PORT` |
| `kafka`, `nats` | `KAFKA_BOOTSTRAP_SERVERS` or `NATS_URL` |
| `lgtm` | `OTEL_EXPORTER_OTLP_ENDPOINT`, `OTEL_EXPORTER_OTLP_PROTOCOL` and, unless already set, `OTEL_SERVICE_NAME` |
| `ministack`, `unleash` | `AWS_ENDPOINT_URL` or `UNLEASH_URL` |
| [`gcs`, `pubsub`](../guides/cloud-services.md) | `STORAGE_EMULATOR_HOST` for Storage. `PUBSUB_EMULATOR_HOST` and `PUBSUB_PROJECT_ID` for Pub/Sub. |
| [`azurite`](../guides/cloud-services.md) | `AZURE_STORAGE_CONNECTION_STRING` for Blob, Queue and Table Storage |

Kubernetes supplies credentials through Secret references at runtime. `bothy addons --json` lists defaults and key names. Bothy rejects conflicting variables in `env` or `container.env`, including overlapping PostgreSQL and PostGIS connections. For a different variable name or custom image, [reference individual keys](#managed-services) instead.

### Managed services

Run `bothy addons` or `bothy addons --json` to browse the catalogue without starting a cluster. In a fresh directory, try `bothy init --addons mysql,postgis,rabbitmq,kafka`. For an existing `bothy.yaml`, add `addons: [mysql, postgis, rabbitmq, kafka]`. Run `bothy up`, then `bothy ports` to see the assigned loopback addresses.

| Add-on | Address inside the workspace | Kubernetes Secret | Password key |
| --- | --- | --- | --- |
| MySQL | `mysql:3306` | `bothy-mysql` | `MYSQL_PASSWORD` |
| PostGIS | `postgis:5432` | `bothy-postgis` | `POSTGRES_PASSWORD` |
| RabbitMQ | `rabbitmq:5672` (AMQP), `rabbitmq:15672` (management) | `bothy-rabbitmq` | `RABBITMQ_DEFAULT_PASS` |
| Kafka | `kafka:9092` | None | Local plaintext broker |

Bothy generates credentials separately for each workspace. MySQL and RabbitMQ use the username `bothy`. PostGIS uses `postgres`. Both databases start with an `app` database and keep their own volumes across `bothy down`. PostGIS runs alongside a separate `postgres` service if you enable both. Its [multi-architecture image](https://hub.docker.com/r/imresamu/postgis) is pinned by digest. RabbitMQ and Kafka use disposable storage.

Reference the keys your application needs in `projects.api.container.env`. For example, an API that expects `DB_PASSWORD` can read the MySQL application password directly.

```yaml
projects:
  api:
    image: example/api:latest
    container:
      env:
        - name: DB_PASSWORD
          valueFrom:
            secretKeyRef: {name: bothy-mysql, key: MYSQL_PASSWORD}
addons: [mysql]
```

Press `d` on a database in `bothy ui` or run `bothy db connect --service mysql`. MySQL supports interactive connections only. Use `--service postgis` with `connect`, `seed`, `snapshot`, `snapshots` and `restore`. Named PostGIS snapshots are separate from the default `postgres` snapshots.

Kafka advertises the assigned host port to local clients. To prefer port 19092 on your machine, forward the host listener on 29092. Applications in the cluster always use `kafka:9092`. If port repair cannot reclaim the advertised port, rerun `bothy up`.

```yaml
addons:
  kafka:
    ports: [{port: 29092, localPort: 19092}]
  mysql:
    ports: []
```

For these four services, `ports: []` disables host access and keeps internal ports available. Supplying an explicit `image` switches to a custom add-on with its own configuration, credentials and storage.

### Local MongoDB

Add `connect: [mongodb]` to a project or job that reads `MONGODB_URI`. On a Bothy-managed Kind or Apple cluster, this starts an authenticated single-member replica set named `bothy`. The application user has read and write access to `app`. Bothy waits for a writable primary and an authenticated read.

To try a change stream, run the following from [examples/mongodb](../../examples/mongodb). The worker copies new orders into receipts. This example uses Kind, `jq`, `kubectl` and [mongosh](https://www.mongodb.com/docs/mongodb-shell/install/).

```sh
bothy up --runtime kind
bothy wait
ns=$(bothy plan --json | jq -r .namespace)
address=$(bothy ports --json | jq -r '.["mongodb:27017"]')
file="${BOTHY_HOME:-$HOME/.local/share/bothy}/clusters/kind-bothy-local.kubeconfig"
kubectl --kubeconfig "$file" --context kind-bothy-local -n "$ns" \
  get secret/bothy-mongodb -o jsonpath='{.data.MONGODB_URI}' |
  ADDRESS="$address" mongosh --nodb --quiet --norc --eval '
    const uri = Buffer.from(require("fs").readFileSync(0, "utf8"), "base64").toString()
    const app = connect(uri.replace("mongodb:27017", process.env.ADDRESS) + "&directConnection=true")
    const id = app.orders.insertOne({item: "tea"}).insertedId
    for (let i = 0; i < 50; i++) {
      if (app.receipts.findOne({_id: id})) { print("Receipt found"); quit(0) }
      sleep(100)
    }
    quit(1)'
bothy down
```

Expect `Receipt found`. The laptop uses the assigned loopback port and [direct connection](https://www.mongodb.com/docs/manual/reference/connection-string-options/#mongodb-urioption-urioption.directConnection). The worker uses the in-cluster hostname. Keep the URI private.

Disabling the last dependent project stops MongoDB on the next launch unless it’s listed under `addons`. Restarts and `bothy down` preserve the `mongodb-data` claim and both Secrets, `bothy-mongodb` and `bothy-mongodb-bootstrap`. If storage is unavailable or credentials no longer match the claim, restore the original resources or choose a fresh environment with `bothy up -e fresh`. Bothy’s SQL seed, backup and restore commands do not apply to MongoDB.

### Custom add-ons

For disposable services use `addons: [redis, nats, mailpit]`. Applications connect to `redis:6379`, `nats:4222` and `mailpit:1025` (SMTP). Run `bothy ports` for the Redis, NATS and Mailpit web addresses. These presets have no persistent storage. Use `valkey` for a persistent cache.

For a shared local service, add a published image alongside the built-in add-ons. Bothy waits for each add-on before running jobs and starting the application.

```yaml
addons:
  postgres: {}
  mail:
    image: axllent/mailpit:v1.27.0
    ports:
      - {port: 1025}
      - {port: 8025, localPort: 8025}
```

Send SMTP to `mail:1025` from your applications. Open the forwarded Mailpit port to read messages. To reuse the settings, put the mapping under `mail` in its own file and reference it with `mail: {file: ./addons/mail.yaml}`. Custom add-ons also accept `env`, `container` and `pod`.

## Projects and jobs

See the [complete field reference](projects.md#project-fields), [jobs](projects.md#jobs) and [custom manifests](../guides/manifests.md). For `configs/dev.yaml` defaults, use the [checkout guide](../development/checkout.md).

## Infrastructure

Select optional services under `addons` in `bothy.yaml`. Bothy starts them with `bothy up` or `bothy dev` and includes the dependencies they need.

On an existing cluster, check the [limits on node settings, controllers and log collection](providers.md#existing-cluster-requirements) before enabling infrastructure.

| Add-on | Configuration |
| --- | --- |
| `inotify` | Raises the watch-instance limit inside selected nodes. |
| `sealed-secrets`, `secrets` | Installs the controller and seals each configured env file into the namespace. Install the `kubeseal` CLI for sealing. |
| `postgres`, `databases` | PostgreSQL with persistent storage and a generated local password. `databases` lists extra databases to create. |
| `valkey` | Persistent Valkey service on port 6379. |
| `unleash` | Creates its database and seeds the flags in `flags`. Set a flag to true to enable it on first creation. Later runs preserve changes made in the UI. The instance uses local development authentication settings. |
| `ministack`, `aws-services` | Persistent AWS emulator on port 4566. AWS resources and Lambda registration require AWS CLI v2. |
| `lgtm` | Grafana, Loki, Tempo and Prometheus in one service, Alloy pod log collection, a [service dashboard](../guides/observability.md#add-grafana-to-the-welcome-api) and a k6 dashboard. Vector forwards Lambda logs to MiniStack when both add-ons are enabled. Point applications at `http://lgtm:4318` for OTLP/HTTP. |

For a different add-on image, local port, or configuration, use a mapping. The `images` and `patches` fields are standard Kustomize lists. Set `ports: []` to disable that add-on’s host forwards.

```yaml
addons:
  postgres:
    images: [{name: postgres, newName: postgis/postgis, newTag: "16-3.5"}]
    ports: [{port: 5432, localPort: 55432}]
  valkey: {}
databases: [app]
secrets:
  app-settings: .local/app.env
flags: {welcome: false}
```

New `postgres` volumes default to PostgreSQL 19. The override above creates a PostgreSQL 16 volume. Bothy checks the image’s `postgres --version` and reads `PG_VERSION` from existing data in a temporary pod with a read-only mount. The image must provide `sh`, `cat` and `postgres` on its path.

The built-in `postgis` add-on uses PostgreSQL 16 for compatibility with existing volumes. The standalone [PostGIS example](../../examples/postgis/Dockerfile) runs PostgreSQL 18 with PostGIS 3.5 on amd64 and arm64.

After `bothy down`, the default image selection keeps PostgreSQL 16 data and unlabelled legacy volumes on 16. Keep the PostGIS override for that volume. Bothy refuses to replace a custom image with its default Alpine image, which can lack required extensions or collations. If an older volume was labelled 19 but contains 16 data, restore its original image override. To change major versions, [take a snapshot](#postgresql-snapshots) and restore it into a new environment.

For the CLI, use [`bothy db`](#postgresql-snapshots) to manage data. The [checkout database targets](../development/checkout.md#database-targets) operate on the Make examples.

## Local AWS and Lambda

The [stack example](../../examples/checkout/stack.yaml) provisions S3, SNS, SQS, an SNS subscription with a filter, an API Gateway route, an S3 object-created notification and an SQS Lambda mapping. Use `aws.secrets` to map Secrets Manager names to local files. AWS commands run against the port-forwarded emulator using test credentials. The default region is `eu-west-1`.

From a [Bothy checkout](../development/checkout.md#choose-an-example), run `make setup DEV_CONFIG=examples/checkout/stack.yaml` followed by `make dev DEV_CONFIG=examples/checkout/stack.yaml`. In a second terminal, invoke the function on its forwarded port.

```sh
curl -sS -X POST http://localhost:9000/2015-03-31/functions/function/invocations -d '{}'
```

A published ZIP function uses the AL2023 runtime image, an executable named `bootstrap` in the archive root, and the following project settings.

```yaml
projects:
  handler:
    deploy: true
    image: public.ecr.aws/lambda/provided:al2023
    ports: [{port: 8080}]
    lambda:
      timeout: 60
      architecture: arm64
      artifact: {path: .local/function.zip}
```

For your own `bothy.yaml`, run `bothy up`. For the checkout example, repeat `make setup` with the same `DEV_CONFIG` before `make dev`. Bothy creates the artifact bucket, validates the ZIP and optional ELF architecture, uploads it under a SHA-256 key, and changes the workload’s ConfigMap when the code changes. Replace `path` with `url` for an HTTPS download, or use a release asset provider.

```yaml
artifact: {github: owner/project, tag: latest, asset: "*_linux_arm64.zip"}
# Or use a GitLab path, optional host and a fallback CI artifact for rolling tags.
# artifact: {gitlab: group/project, tag: pre, asset: "*_arm64.zip", job: build, ref: main, jobArtifact: dist/function.zip}
```

Use `gh` or `glab` with access to the release. Tags can be explicit versions, `latest`, or `pre`. The asset pattern should match a single ZIP. Registered functions are named `bothy-<project>`. Vector uses the corresponding `/aws/lambda/bothy-<project>` log group.

## Builds and disk usage

Kind loads locally built images through Skaffold. Apple Container builds Dockerfiles natively and pushes to a loopback Zot registry on port 5526. Override `APPLE_REGISTRY_PORT` before starting the registry or use `APPLE_IMAGE_BACKEND=docker` with a running Docker daemon. Apple builds default to 6 GB of builder memory. Override `APPLE_BUILDER_MEMORY` when needed.

For pure Go services, pass a Skaffold `ko` definition with `main: ./cmd/server` and install Go. The optional [CGO builder](../../internal/deploy/images/build.go) also handles Linux Go Lambda binaries that need libvips. Set `cgoMain: ./cmd/lambda` on a locally built project to use it.

Apple nodes reclaim temporary image archives and unused blocks after imports, starts and restores. The native build wrapper serializes builds, prunes the BuildKit cache to a target of about 20 GB and stops the shared Apple builder after a build.

Zot keeps the five most recently pushed tags per image and every tag pushed within the last hour. Its [retention policy](../../deployments/assets/zot/config.json) also removes untagged manifests. The cache at `~/Library/Caches/Bothy/registry` survives cluster deletion.

In a [Bothy checkout](../development/checkout.md), `make disk-usage` warns when the selected nodes, registry container, Zot cache and native builder together reach 60 GB. If a component cannot be measured, the report marks the total as incomplete and still warns when the measured components reach the threshold.

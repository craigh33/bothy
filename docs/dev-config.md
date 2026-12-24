# Configuration and operations

Use the [CLI guide](getting-started.md) for an application’s `bothy.yaml` or the [checkout guide](checkout.md) for Make targets and `dev.yaml`.

## CLI workspaces

The CLI finds the nearest `bothy.yaml` in the current directory or its parents. Pass `-f path/to/file.yaml` to select another file. For machine-specific paths and ports, add a gitignored `bothy.local.yaml` next to `bothy.yaml`. Mappings merge recursively. Lists replace existing lists. Keep credentials out of both files and use the secrets settings below. Only launch configurations you trust. A project can run build commands on your machine.

Projects default to enabled. An image takes precedence over a local context unless you set `build: true` or choose `bothy dev NAME`. If no context is specified for an image, selecting local development looks for a sibling directory named after the project. A bare `port` is forwarded to the same host port, or 8080 for privileged ports. Use `ports` for multiple ports or to specify a preferred host port. Run `bothy ports` for actual assignments.

Use `--profile NAME` to select a set of projects. Jobs with matching `when` entries and configured infrastructure start automatically. `bothy up --published` requires an image for every selected service. `bothy render` prints the manifests without starting a cluster.

By default Bothy uses a running Apple Container installation on macOS or Kind with Docker. Use `--runtime apple` or `--runtime kind` to choose. The default cluster is `bothy-local`. Run `bothy up --cluster demo` for a separate `bothy-demo` cluster. Stop the workspace before switching. Runtime, cluster, selected sources, kubeconfigs and generated files live under `~/.local/share/bothy` or `BOTHY_HOME`. The state directory must be writable and private.

`up` leaves workloads and loopback forwards running. Repeat it after a reboot or if a forward exits. `dev` owns its watch and forwards until Ctrl-C. `down` removes labelled Deployments, Jobs, DaemonSets and Services in this workspace and retains the cluster, secrets and persistent volumes. Custom overlays can create other resources, including cluster-wide objects. Use a dedicated cluster if they need isolation.

### Repository discovery

`bothy discover` checks local paths without downloading anything. To fetch a missing checkout, add `repo: https://github.com/acme/api.git` to the project and run `bothy discover api --clone`. Bothy clones into `../api` by default. Set `context` to choose another visible sibling directory. An optional `ref` selects a branch or tag. Use HTTPS or `ssh://git@host/path` with credentials managed by Git. Existing paths are left alone. Review the repository and build files before running `bothy dev api`.

### Finding running services

Use `bothy list --json` for workspace IDs, paths and live deployment counts. Select a saved workspace with `-w NAME` or `-w ID` instead of `-f`. For example, `bothy ports -w shop --json` prints addresses keyed by service and port. Stopped and unreachable workspaces have no readiness counts.

For a stable HTTP address, set `httpPort` to a forwarded TCP service port, run `bothy up` and leave `bothy proxy` running in another terminal. It listens on `127.0.0.1:8888` by default. Use `--port` to change it. For service `api` in workspace `shop`, visit `http://api.shop.localhost:8888`. When two copies are running, use `http://api.shop.<id>.localhost:8888` for each. For clients without wildcard localhost resolution, use `curl --resolve api.shop.localhost:8888:127.0.0.1 http://api.shop.localhost:8888/`.

`bothy status` shows each service's source, ready replicas, restarts, current status and host ports. Use `--json` in scripts or `--pods` for the Kubernetes listing. If a container keeps restarting, try `bothy events --warnings` and `bothy logs api --previous`. To print recent logs and exit, use `bothy logs api --tail 20 --follow=false`.

### Named environments

`bothy up -e preview` creates a second workspace from the current config. Each environment has its own namespace, volumes, credentials, ports and remembered source choices. Use `bothy use local api -e preview` to change just the preview. Use `-e default` or omit `-e` for the original workspace. A profile selects services within an environment, so you can combine `-e preview` with `--profile frontend`.

From any directory use `-w shop@preview` or the ID from `bothy list`. For services with `httpPort`, the proxy serves `api.shop.preview.localhost` and the worktree-specific ID address. If two worktrees share a name and environment, use their IDs.

`bothy list` flags missing configs and lost port forwards. Run `bothy ports -w shop@preview --repair` to reconnect failed forwards from `bothy up`. A busy port gets a new assignment. Healthy forwards and pods keep running. After deleting a worktree, `bothy down -w ID` can still stop its workloads and retain its data.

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

Run `bothy init --compose path/to/compose.yaml` from the directory where you want `bothy.yaml`. The importer accepts literal images, local builds with an optional Dockerfile, short TCP port mappings, list-form entrypoints and commands, and string environment mappings. Review any environment values before committing. Bothy never reads your Compose `.env` file. It stops on unsupported settings such as interpolation, volumes, networks and `depends_on` before writing the config.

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
| `rabbitmq` | `RABBITMQ_HOST`, `RABBITMQ_PORT`, `RABBITMQ_USER`, `RABBITMQ_PASSWORD` |
| `redis`, `valkey`, `mailpit` | `REDIS_HOST` and `REDIS_PORT`, `VALKEY_HOST` and `VALKEY_PORT`, or `SMTP_HOST` and `SMTP_PORT` |
| `kafka`, `nats` | `KAFKA_BOOTSTRAP_SERVERS` or `NATS_URL` |
| `lgtm` | `OTEL_EXPORTER_OTLP_ENDPOINT`, `OTEL_EXPORTER_OTLP_PROTOCOL` |
| `ministack`, `unleash` | `AWS_ENDPOINT_URL` or `UNLEASH_URL` |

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

`make dev-config` creates an ignored `dev.yaml` from the example if it is missing. It writes the selected Skaffold modules and Kustomize overlays to `deployments/k8s/overlays/.local-dev/` for inspection. Each setup, render or watch invocation uses its own overlay directory. `make render` works offline once the tools are installed.

| Field | Meaning |
| --- | --- |
| `deploy` | Enable a project. Jobs are enabled by default. |
| `image`, `tag` | Use a registry reference with an embedded tag or digest, or supply the tag separately. An explicit `tag` overrides the embedded tag. |
| `build`, `context`, `dockerfile`, `buildArgs` | Build from local source. Dockerfile defaults to `Dockerfile` in the context. |
| `buildSecrets` | List BuildKit secret mounts by ID and environment variable or source file, e.g. `[{id: npmrc, env: NPMRC}]`. Consume them with `RUN --mount=type=secret,id=npmrc` in the Dockerfile. |
| `ko`, `custom`, `cgoMain` | Use a Skaffold ko or custom artifact definition in place of a Dockerfile. |
| `ports` | List container ports. Add `localPort` for a TCP port-forward. Kubernetes Services also support UDP and SCTP. |
| `connect` | Start [service dependencies](#connect-an-application-to-a-service) and supply client settings to this project or job. |
| `env` | Map environment variable names to literal values. Quote strings such as `"true"`. |
| `container`, `pod` | Kubernetes container and PodSpec fields, including command, args, envFrom, probes, resource limits, volumes and imagePullSecrets. |
| `overlay` | Path to a Kustomize directory for a project that already owns its manifests. Use the project name as the image placeholder. |
| `platform` | For a published image, explicitly preload and pin a platform such as `linux/amd64`. Omit it for normal multi-architecture image pulls. Running foreign binaries requires working emulation on the node. |
| `lambda` | Register a selected service implementing the AWS Lambda Runtime Interface Emulator protocol with MiniStack. |
| `when` | A job runs when any listed project is deployed. Omit to always run the job. |

Jobs run in declaration order before applications. Bothy recreates each named Job and waits up to five minutes for completion. A failure stops deployment. Give the Job its own published image or a custom Job overlay. Depend on database services through the optional infrastructure, which starts before the jobs.

`make build` builds selected local projects. `make dev DEV_FLAGS=--published` selects every configured project and uses its published image. Each project needs an `image` for this mode.

With a custom overlay, put pod and service settings in its manifests. Bothy supplies namespace, image selection and Skaffold port forwards. For native Apple builds, the main container and Deployment in a custom overlay should carry the project name. See the [worker base](../deployments/k8s/base/worker) and [local overlay](../deployments/k8s/overlays/local/worker).

## Infrastructure

Select optional services in `addons`. `make setup` brings them up and leaves them running between watch sessions. You can also run individual Make targets, such as `make valkey`, after setup. Dependencies are enabled automatically when selected in the config.

| Add-on | Configuration |
| --- | --- |
| `inotify` | Raises the watch-instance limit inside selected nodes. |
| `sealed-secrets`, `secrets` | Installs the controller and seals each configured env file into the namespace. Install the `kubeseal` CLI for sealing. |
| `postgres`, `databases` | PostgreSQL with persistent storage and a generated local password. `databases` lists extra databases to create. |
| `valkey` | Persistent Valkey service on port 6379. |
| `unleash` | Creates its database and seeds the flags in `flags`. Set a flag to true to enable it on first creation. Later runs preserve changes made in the UI. The instance uses local development authentication settings. |
| `ministack`, `aws-services` | Persistent AWS emulator on port 4566. AWS resources and Lambda registration require AWS CLI v2. |
| `lgtm` | Grafana, Loki, Tempo and Prometheus in one service, Alloy pod log collection, and a k6 dashboard. Vector forwards Lambda logs to MiniStack when both add-ons are enabled. Point applications at `http://lgtm:4318` for OTLP/HTTP. |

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

`make restore POSTGRES_DUMP=.local/demo.pgc POSTGRES_DATABASE=app` restores a custom-format archive into an existing local database. The restore replaces the objects listed in the dump in one transaction. Add `POST_RESTORE_SQL=.local/after.sql` for follow-up SQL. `make seed SEED_FILE=.local/seed.sql POSTGRES_DATABASE=app` applies your own seed file. `make api-keys` accepts the same arguments for applications that seed development keys with SQL.

## Local AWS and Lambda

The [stack example](../examples/stack.yaml) provisions S3, SNS, SQS, an SNS subscription with a filter, an API Gateway route, an S3 object-created notification and an SQS Lambda mapping. Use `aws.secrets` to map Secrets Manager names to local files. AWS commands run against the port-forwarded emulator using test credentials. The default region is `eu-west-1`.

With `make dev` running for the stack example, invoke the function directly on its forwarded container port.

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

Run setup with this configuration before dev. Bothy creates the artifact bucket, validates the ZIP and optional ELF architecture, uploads it under a SHA-256 key, and changes the workload’s ConfigMap when the code changes. Replace `path` with `url` for an HTTPS download, or use a release asset provider.

```yaml
artifact: {github: owner/project, tag: latest, asset: "*_linux_arm64.zip"}
# Or use a GitLab path, optional host and a fallback CI artifact for rolling tags.
# artifact: {gitlab: group/project, tag: pre, asset: "*_arm64.zip", job: build, ref: main, jobArtifact: dist/function.zip}
```

Use `gh` or `glab` with access to the release. Tags can be explicit versions, `latest`, or `pre`. The asset pattern should match a single ZIP. Registered functions are named `bothy-<project>`. Vector uses the corresponding `/aws/lambda/bothy-<project>` log group.

## Builds and disk usage

Kind loads locally built images through Skaffold. Apple Container builds Dockerfiles natively and pushes to a loopback Zot registry on port 5526. Override `APPLE_REGISTRY_PORT` before starting the registry or use `APPLE_IMAGE_BACKEND=docker` with a running Docker daemon. Apple builds default to 6 GB of builder memory. Override `APPLE_BUILDER_MEMORY` when needed.

For pure Go services, pass a Skaffold `ko` definition with `main: ./cmd/server` and install Go. The optional [CGO builder](../internal/stack/build.go) also handles Linux Go Lambda binaries that need libvips. Set `cgoMain: ./cmd/lambda` on a locally built project to use it. The [PostGIS Dockerfile](../deployments/k8s/overlays/local/postgres/Dockerfile) is available for projects that maintain their own PostGIS image.

Apple nodes reclaim temporary image archives and unused blocks after imports, starts and restores. The native build wrapper serializes builds, prunes the BuildKit cache to a target of about 20 GB and stops the shared Apple builder after a build.

Zot keeps the five most recently pushed tags per image and every tag pushed within the last hour. Its [retention policy](../assets/zot/config.json) also removes untagged manifests. The cache at `~/Library/Caches/Bothy/registry` survives cluster deletion.

`make disk-usage` warns when the selected nodes, registry container, Zot cache and native builder together reach 60 GB. If a component cannot be measured, the report marks the total as incomplete and still warns when the measured components reach the threshold.

## GitHub releases

After CI passes on main, Release Please uses Conventional Commits to open or update a release PR. Review the changelog and version before merging. If GitHub asks for workflow approval on a bot-created PR, approve the checks before merging.

On the version change, CI records a prerelease candidate for the tested tree, verifies its manifest and builds the stable CLI. Release Please creates the stable GitHub release. The same workflow verifies the tag and attaches the release manifest, macOS and Linux archives for ARM64 and AMD64, and `checksums.txt`.

Manual tags still work. Push a candidate such as `v0.2.0-pre.1` to publish a prerelease. A manual stable tag must match the candidate’s repository, version and Git tree.

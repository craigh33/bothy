# Project settings

Use this reference for `bothy.yaml` in your application repository. For a first run, follow the [working example](getting-started.md#run-the-welcome-api). The [Make targets](checkout.md) in Bothy’s own checkout read `configs/dev.yaml` and have different defaults.

## Files and overrides

Bothy looks in the current directory, then each parent, for `bothy.yaml`. Use `bothy up -f path/to/team.yaml` to choose another file. The directory containing that file is the base for relative paths in the YAML, even when you run commands from a subdirectory. Choose the [Kubernetes runtime and context](providers.md) with CLI flags.

| File | What goes there | Commit it? |
| --- | --- | --- |
| `bothy.yaml` | Shared projects, build paths, ports and dependencies | Yes |
| `bothy.local.yaml` | Personal paths and port preferences | No, add it to `.gitignore` |
| `Dockerfile` and `.dockerignore` | Build steps and files excluded from the build context | Yes, for local Docker builds |

For `team.yaml`, the override is `team.local.yaml`. Bothy merges mappings recursively and replaces lists and [team preview links](#team-preview-links). For example, if `api` uses `port: 8080`, the following local file builds a sibling checkout without changing the shared settings.

```yaml
# bothy.local.yaml
projects:
  api:
    build: true
    context: ../my-api
```

If the shared project uses `ports`, repeat the full list in your override to change a host port. Keep credentials out of both files. Builds and custom commands can run code on your machine, so review configurations before launching them.

## Top-level keys

Managed workspaces require `projects`. Give each project or job a unique lowercase name starting with a letter, using letters, digits and internal hyphens, up to 63 characters. Generated workloads and Services use the project name. Helm charts can use [different resource names](#helm-settings).

| Key | Value and default |
| --- | --- |
| `name` | Workspace name for `bothy list` and `-w`. Defaults to `bothy`. Same naming rules, up to 40 characters. The config path and optional environment determine isolation. |
| `projects` | Map of service names to the [project settings below](#project-fields). At least one project must be enabled. |
| `external` | Optional map of [services operated by another team or tool](#service-ownership). Defaults to empty. |
| `skaffold` | Map of [standalone team pipelines](skaffold.md). Each entry needs `file`, `modules`, `context` and `namespace`. Optional `profile` selects a Skaffold profile. |
| `profiles` | Map of names to project lists. Use `profiles: {frontend: [web, api], full: ["*"]}` and `bothy up --profile frontend`. |
| `connections` | Named [existing Secret references](#existing-connections) for projects and jobs. |
| `addons` | List of names or a map of [add-on settings](dev-config.md#managed-services). Use `bothy addons` to list presets, including [local cloud services](cloud-services.md). Explicit entries start in every profile. |
| `jobs` | Named [one-off tasks](#jobs) that run before the applications. |
| `databases` | PostgreSQL database names to create. Use this or `addons.postgres.databases` once. |
| `flags` | Map of flag names to initial booleans for [Unleash](dev-config.md#infrastructure). |
| `secrets` | Map of Secret names to local environment files for [sealed secrets](dev-config.md#infrastructure). |
| `aws` | [MiniStack configuration](dev-config.md#local-aws-and-lambda) for buckets, queues, topics, subscriptions and secrets. |

## Service ownership

Use `projects` for services Bothy deploys, including copies of CI images. Use `external` to reserve the names and targets of services the team operates. From [examples/ownership](../examples/ownership), run `bothy plan` or `bothy services --json` to check who runs each service.

```yaml
name: shop
projects:
  web: {image: nginx:stable-alpine, port: 80}
external:
  worker: {owner: skaffold, context: team-dev, namespace: orders, deployment: worker}
  payments: {owner: linked, context: team-dev, namespace: billing, deployment: payments}
```

`bothy up` starts only `web`. `bothy down` stops that copy. Declaring a service leaves the team’s Skaffold session, deployments and forwards alone. To read health, logs or events for `payments`, [attach it explicitly](cli.md#inspect-a-linked-deployment).

| External field | Meaning |
| --- | --- |
| `owner` | `skaffold` for a team-run session or `linked` for an existing deployment. Required. |
| `context` | Kubernetes context name for the team target. Required. |
| `namespace` | Team namespace, separate from the Bothy workspace namespace. Required. |
| `deployment` | Deployment name in that namespace. Required. |
| `container` | Container name. Required to attach a deployment with multiple containers. |

Give each service one owner. Use unique service names and declare each context, namespace and deployment combination once. Run `bothy down` before changing ownership. The config watcher keeps the current launch running if a change conflicts.

## Project fields

Every field in the following tables goes under `projects.<name>`. The keys are case-sensitive. Start with one source and a port if you need host access.

```yaml
projects:
  api:
    context: ./api
    port: 8080
  cache:
    image: valkey/valkey:8-alpine
    ports: [{port: 6379}]
```

### Source and selection

| Field | Type | Behaviour when set or omitted |
| --- | --- | --- |
| `deploy` | boolean | Defaults to `true`. A profile replaces this choice. [Workspace switches](cli.md#change-a-service) override the profile. Naming a project in `bothy dev NAME` enables it for that session. |
| `image` | string | Published image with optional tag or digest. Without a published source, Bothy builds locally unless a [Helm chart](#helm-settings) supplies the image. |
| `artifact` | map | Select a [published image by digest](#use-a-skaffold-build-result) from a local Skaffold result using `file` and `image`. Omit `image` and `tag` at project level. |
| `tag` | string | Overrides the tag on a published image. The default is the embedded tag or `latest`. Incompatible with a digest. |
| `build` | boolean | Set `true` to build locally even with an image. Set `false` to use a published image or the chart’s default. |
| `context` | path | Directory sent to the builder, relative to the config. Defaults to `.` for a source-only app. With `repo` or a local build of an image-backed project it defaults to `../<name>`. [Path examples](getting-started.md#choose-the-build-context). |
| `repo` | URL | Optional HTTPS or `ssh://git@host/path` URL for `bothy discover NAME --clone`. Clone targets must be visible sibling directories. Existing directories are left alone. |
| `ref` | string | Optional branch or tag for that clone. Requires `repo`. Defaults to the repository’s default branch. |
| `platform` | string | Optional platform for a published image on a Bothy-managed cluster, such as `linux/amd64`. Omit on existing clusters so Kubernetes selects the image. Foreign binaries need emulation on the node. |

`bothy use local api` and `bothy use published api` remember a source per workspace. Disabling a project skips its build and preserves that choice. `bothy use default api` clears it. For a single run, `bothy dev api` builds the API and enabled source-only projects, using published images for other projects that have them. `--published` requires a published source for each selected application unless supplied by a chart.

### Use a Skaffold build result

To rebuild one service while keeping another at the version built by CI, copy the trusted JSON from [`skaffold build --file-output=builds.json`](https://skaffold.dev/docs/references/cli/#skaffold-build) into the config directory. Bothy reads the file when selecting a published source. Disabled projects and local builds skip it.

Try [the example](../examples/artifacts) with a [build from `main`](getting-started.md#install-with-go). Its [sample result](../examples/artifacts/builds.json) pins BusyBox as the worker. The API uses the [welcome project](../examples/welcome/api).

```yaml
name: artifacts
projects:
  api:
    context: ../welcome/api
    port: 8080
    connect: [mailpit]
  worker:
    artifact: {file: builds.json, image: worker}
    container:
      command: [sh, -c]
      args: ["while true; do wget -qO- http://api:8080/; sleep 10; done"]
```

From the Bothy checkout, run the following commands.

```sh
cd examples/artifacts
bothy plan --json
bothy dev api
```

The plan shows `api` as local and the resolved `worker` digest in `services[].image`. Edit the text returned by `GET /` in `../welcome/api/main.go`. After the rebuild, run `bothy logs worker --tail 5 --follow=false` in another terminal in the same directory. The worker polls the updated API every ten seconds with the same image. Stop the watch with Ctrl-C and run `bothy down`.

Use a regular file up to 4 MiB under the config directory. `artifact.image` must match exactly one `builds[].imageName`. Its `tag` must include a complete repository and digest. A tag alone can change and Bothy rejects it. To pin the same image directly, replace the `artifact` line with `image: docker.io/library/busybox@sha256:5b0da975d434fb4475a57a353c505122dffbe8b066b7414a3a4391e20bc41028`.

### Build options

| Field | Type | Behaviour when set or omitted |
| --- | --- | --- |
| `dockerfile` | path | Defaults to `Dockerfile` inside `context`. For a root context, `dockerfile: services/api/Dockerfile` can copy files from elsewhere in the repository. |
| `buildArgs` | string map | Docker build arguments, for example `buildArgs: {MODE: debug}`. Use strings for numbers and booleans. |
| `buildSecrets` | list of maps | Each entry needs `id` and exactly one of `env` or `src`. Example `[{id: npmrc, env: NPMRC}]`. Read it with `RUN --mount=type=secret,id=npmrc` in the Dockerfile. |
| `cgoMain` | path | Go main package directory under `context` for the [libvips builder](dev-config.md#builds-and-disk-usage). |
| `ko` | map | Skaffold ko build definition, such as `ko: {main: ./cmd/server}`. Requires Go. |
| `custom` | map | Skaffold custom build definition including the build command and dependencies. |

Choose one builder. Bothy checks `cgoMain`, `ko` and `custom` in that order and otherwise uses the Dockerfile.

### Network and runtime

| Field | Type | Behaviour when set or omitted |
| --- | --- | --- |
| `port` | integer | One TCP container port, 1–65535. Bothy prefers the same loopback port, or 8080 for ports below 1024. |
| `ports` | list | Use instead of `port`. Each entry needs `port`. Optional `protocol` is `TCP` (default), `UDP` or `SCTP`. Set `localPort` for a TCP forward. Without it, the port is internal. Omit both fields for a worker. |
| `httpPort` | integer | Opt into [HTTP proxy routing](dev-config.md#finding-running-services). Must match a forwarded TCP **service** port. |
| `preview` | map | Display an optional [team preview link](#team-preview-links) separately from local addresses. |
| `connect` | list of names | Use existing connections or start [built-in dependencies](dev-config.md#connect-an-application-to-a-service) for this project and provide their client variables. Switching profiles stops dependencies that no selected project or job needs. Explicit add-ons, volumes and secrets are retained. Overlapping variable names cause an error. |
| `env` | string map | Environment variables for the running app. For example, `env: {LOG_LEVEL: debug, FEATURE_X: "true"}`. |
| `container` | map | Kubernetes container fields such as `command`, `args`, `envFrom`, `readinessProbe`, `resources` and `volumeMounts`. Bothy owns the name and image. |
| `pod` | map | Kubernetes PodSpec fields such as `volumes`, `securityContext` or `imagePullSecrets`. Bothy supplies `containers`. |
| `overlay` | path | Directory containing `kustomization.yaml`. [Use your own manifests](manifests.md#kustomize). Define runtime settings there. |
| `devPatch` | object | [Add development variables](manifests.md#development-environment) from `env` and `connect` to the specified `deployment` and `container` in a Kustomize overlay or [Helm chart](manifests.md#patch-a-development-release). |
| `helm` | map | [Install a local or remote chart](manifests.md#helm) with ordered values files. [Fields below](#helm-settings). |
| `lambda` | map | Register a [local Lambda](dev-config.md#local-aws-and-lambda). ZIP contents must fit the [250 MiB uncompressed limit](https://docs.aws.amazon.com/lambda/latest/dg/gettingstarted-limits.html). Accepts `port` (8080), `timeout` (60 seconds), `architecture` (`arm64`), `bucket` (`bothy-lambda-artifacts`), `artifact`, `buckets`, `queues` and `routes`. |

For example, `ports: [{port: 80, localPort: 8088}, {port: 9090}]` exposes both ports to other containers. Only port 80 gets a host forward. Set `httpPort: 80` for the proxy. Use `bothy ports` for actual addresses because Bothy can substitute a free port.

## Existing connections

Use `connect` with a named connection to pass an existing Kubernetes Secret into a project or job. The Secret must exist in the workspace namespace. Set each environment variable to the key it should read.

```yaml
name: shop
connections:
  orders-db:
    secret: orders-client
    keys: {MONGODB_URI: uri}
projects:
  api:
    image: busybox:1.37
    connect: [orders-db]
    container:
      command: [sh, -ec, 'test -n "$MONGODB_URI" && exec sleep 3600']
jobs:
  verify:
    image: busybox:1.37
    connect: [orders-db]
    when: [api]
    container:
      command: [sh, -ec, 'test -n "$MONGODB_URI"']
```

In [the example directory](../examples/existing-secret), run `bothy plan --json`. The job and service check for a nonempty variable without printing it or connecting to MongoDB. Check `namespace` and `secretRefs` before `bothy up`. Bothy generates a required `secretKeyRef` for each variable. Kubernetes supplies the value at pod startup. A missing Secret or key blocks startup. Bothy never provisions a replacement database. Stop with `bothy down`. The external Secret and database stay in place.

Choose a connection name distinct from built-in services, add-ons, projects and jobs. Personal overrides in `bothy.local.yaml` can replace the Secret name or key. Conflicting variable names fail validation.

### Existing MongoDB

To read a team database, use the [reporter example](../examples/mongodb-existing). Its `orders-db` connection maps the `uri` key of the existing `orders-client` Secret to `MONGODB_URI`. Use a read-only account that can query the `orders` collection. Bothy passes a Secret reference to Kubernetes and never needs the URI.

From `examples/mongodb-existing`, run `bothy plan --runtime kind --json`. Arrange for your team’s Secret manager to supply `orders-client` in the reported namespace when Bothy creates it. If a platform team prepares the namespace first, it must be dedicated to this workspace and carry the `bothy.dev/workspace` label with the plan’s `id`. Leave shared namespaces untouched.

The cluster needs network access to the database. Use your [approved context and kubeconfig](providers.md#runtime-support) in place of `--runtime kind` on both commands if the database is reachable only from that context.

```sh
bothy up --runtime kind
bothy logs reporter --follow=false
bothy down
```

Expect `Orders read permitted`. A missing key prevents the container starting. A denied read leaves the reporter unready and logs `Orders read denied`. Correct access through your team and recreate the client pod. Bothy leaves the team Secret and database untouched. For a separate database managed by Bothy, use [local MongoDB](dev-config.md#local-mongodb).

### Team endpoints

From [examples/linked](../examples/linked), run `bothy plan --json`. The API gets a team URL and a reference to a token in its own namespace. The optional `service` links the endpoint to an entry in `external`. The URL must use HTTPS and contain no credentials, query or fragment.

```yaml
name: shop
external:
  payments: {owner: linked, context: team-dev, namespace: billing, deployment: payments}
connections:
  billing:
    endpoint: {service: payments, variable: PAYMENTS_URL, url: https://payments.dev.example.com/health}
    secret: payments-client
    keys: {PAYMENTS_TOKEN: token}
    checkPath: /health/payments
projects:
  api:
    context: ./api
    port: 8080
    httpPort: 8080
    connect: [billing]
```

Replace the example URL with your team's health endpoint. Provide the `payments-client` Secret before running `bothy up`. The API must already have a network path to Payments. Bothy opens no tunnel.

- `bothy status payments` shows deployment health after you [attach the service](#service-ownership).
- `bothy check api billing --json` asks the running API to check its own access. Only this explicit command sends a HEAD request to the optional `checkPath` through the API's verified local HTTP forward.

The [example handler](../examples/linked/api/main.go) returns 204 for access, 401 or 403 for denial, and 502 for a failed connection. Set `Bothy-Connection: dns` on a 502 to report a failed lookup. Other responses, missing checks and unavailable forwards give `unverified`. Only `ready` exits successfully. No response bodies are shown.

## Team preview links

Add an existing link to a project in `bothy.yaml` or `bothy.local.yaml`. The preview belongs to the team that published it. Bothy only displays the information you provide.

```yaml
projects:
  api:
    image: nginx:alpine
    preview:
      url: https://review.example.org/shop/pr-42
      revision: "a6c480d"
      owner: shop-team
      audience: Team VPN
      expiresAt: "2027-05-21T16:00:00Z"
```

Only `url` is required. Use a plain HTTPS address without credentials, query, fragment or encoded path segments. Keep sensitive data out of the path and metadata. Optional `revision`, `owner` and `audience` are short labels supplied by the project. They do not confer access. `expiresAt` uses RFC3339 with a time zone.

A local `preview` replaces the whole entry so the new URL cannot inherit details from another deployment. Set `preview: null` locally to hide a shared link. [View the preview](cli.md#view-a-team-preview) without starting a workspace.

## Helm settings

Put these fields under `projects.<name>.helm`. A chart supplies its own workload, so configure the pod, container, environment and service connections through chart values. Omit `overlay`, `lambda`, `platform`, `container` and `pod`. Project-level `env` and `connect` require an explicit `devPatch`. Use `port` or `ports` to forward existing Service ports.

| Field | Type | Behaviour when set or omitted |
| --- | --- | --- |
| `chart` | string | Required. A local directory containing `Chart.yaml`, a chart name with `repo`, a configured `alias/chart`, a direct HTTPS `.tgz` URL or `oci://host/path/chart`. |
| `repo` | HTTPS URL | Helm repository containing `index.yaml`. Use with a bare chart name. Omit for other sources. This is separate from `projects.<name>.repo`, which points to Git. |
| `version` | string | Exact chart version, required for remote sources. Use `"1.2.3"`, without a range or `latest`. Omit for local directories. A path like `team/web` is a repository alias and chart when versioned, a local directory otherwise. |
| `values` | list of paths | Optional additional files relative to `bothy.yaml`, applied left to right after the chart’s `values.yaml`. A local override replaces the entire list. |
| `release` | string | Defaults to the project name. Unique in the workspace. Use a lowercase DNS label of at most 53 characters. |
| `deployment` | string | Deployment used for status, logs, shells and restarts. Set its rendered name when ambiguous. |
| `service` | string | Service used for forwarded ports. Set its rendered name when ambiguous. |
| `repositoryKey` | string | Chart value for the image repository. Defaults to `image.repository`. |
| `tagKey` | string | Chart value for the image tag. Defaults to `image.tag`. |
| `imageKey` | string | Single chart value for the full image reference. Use in place of `repositoryKey` and `tagKey`. |

See [remote charts and OCI](manifests.md#remote-charts-and-oci) for a runnable example with two local values files. Only chart packages can be remote. Values files stay on disk beside your project or at another local path.

Bothy looks first for a resource matching the project name, then the release name, then a single resource of that kind. The chart controls the actual DNS name. For example, if `web` renders a Service named `web-site`, another container connects to `web-site:80`.

With just `helm`, `bothy dev NAME` watches chart files and values using the chart’s image. To use `bothy use local NAME` or the dashboard’s `b` shortcut, configure a local build with `context`. If you remove that build, clear the saved choice with `bothy use default NAME`.

Set `context` with `build: false` to keep the chart image for `up` and build locally with `bothy dev NAME`. Set `image` to override the published image. Image overrides take precedence over the values files. [Run the example](manifests.md#try-the-working-example).

## Jobs

Jobs use the same non-Helm workload fields under `jobs.<name>` and need a published `image`. Omit local builds, repository discovery, `httpPort` and host forwards. Use `deploy: false` to disable the job.

| Job-only field | Type | Behaviour |
| --- | --- | --- |
| `when` | list of project names | Run when any listed project is selected. Omit to run on every launch. |

```yaml
jobs:
  check-db:
    image: postgres:16-alpine
    when: [api]
    connect: [postgres]
    container:
      command: [psql, -v, ON_ERROR_STOP=1, -c, "SELECT 1"]
```

Add this block beside `projects`. Bothy starts infrastructure first, then runs jobs in declaration order. A failure or five-minute timeout stops deployment. See the [application guide](getting-started.md) to run and inspect the result.

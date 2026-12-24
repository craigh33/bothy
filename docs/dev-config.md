# Configuration and operations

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

For pure Go services, pass a Skaffold `ko` definition with `main: ./cmd/server` and install Go. The optional [CGO builder](../scripts/build_cgo_ko.sh) also handles Linux Go Lambda binaries that need libvips. Set `cgoMain: ./cmd/lambda` on a locally built project to use it. The [PostGIS Dockerfile](../deployments/k8s/overlays/local/postgres/Dockerfile) is available for projects that maintain their own PostGIS image.

Apple nodes reclaim temporary image archives and unused blocks after imports, starts and restores. The native build wrapper serializes builds, prunes the BuildKit cache to a target of about 20 GB and stops the shared Apple builder after a build.

Zot keeps the five most recently pushed tags per image and every tag pushed within the last hour. Its [retention policy](../scripts/resources/zot/config.json) also removes untagged manifests. The cache at `~/Library/Caches/Bothy/registry` survives cluster deletion.

`make disk-usage` warns when the selected nodes, registry container, Zot cache and native builder together reach 60 GB. If a component cannot be measured, the report marks the total as incomplete and still warns when the measured components reach the threshold.

## GitHub releases

Push a candidate tag such as `v0.1.0-pre.1` to run the Kind test and create a private GitHub prerelease. Its `release-manifest.json` records the repository, commit, Git tree and test run. Push the corresponding stable tag on the same source tree to promote the highest numbered candidate of that version. Bothy distributes source through the tagged repository. Registry images and release assets supplied by applications belong to their respective projects.

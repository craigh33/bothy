# Existing Kubernetes manifests and Helm

[All docs](../README.md)

Have a chart? [Use Helm directly](#helm). For plain manifests, use [Kustomize](#kustomize). If you only have a Dockerfile or published image, [let Bothy generate the workload](../tutorials/getting-started.md).

## Kustomize

Point `projects.web.overlay` at a directory containing `kustomization.yaml`. The path starts at the [project root](../reference/projects.md#files-and-overrides). A typical project has the following files.

```text
my-app/
├── .bothy/bothy.yaml
└── deploy/local/
    ├── kustomization.yaml
    ├── deployment.yaml
    └── service.yaml
```

```yaml
# .bothy/bothy.yaml
name: my-app
projects:
  web:
    image: nginx:stable-alpine
    overlay: ./deploy/local
    port: 80
```

```yaml
# deploy/local/kustomization.yaml
apiVersion: kustomize.config.k8s.io/v1beta1
kind: Kustomization
resources: [deployment.yaml, service.yaml]
```

Name the Deployment, main container and Service `web` to match the project. Use `image: web` in the container as the replacement target. The Service must actually expose port 80 and select your pods. Bothy supplies the namespace, workspace labels, image selection and host forwarding. Put environment, probes, mounts and Service definitions in your manifests. To build locally, replace `image` in `bothy.yaml` with the appropriate `context` and keep the placeholder in the Deployment.

Run `bothy render` and check the image, namespace and Service before `bothy up`.

### Development environment

Prefer an existing team overlay. If you need different variables locally, use `devPatch` to add `env` and `connect` to one named container. The Deployment name must match the project. Put pod and container settings in the overlay.

```yaml
name: shop
connections:
  orders-db:
    secret: orders-client
    keys: {MONGODB_URI: uri}
projects:
  web:
    image: nginx:stable-alpine
    overlay: ./deploy
    devPatch: {deployment: web, container: storefront}
    env: {MODE: development}
    connect: [orders-db]
```

In [the overlay example](../../examples/overlay), run `bothy render`. Only `storefront` receives `MODE=development` and the Secret reference. The observer keeps its own settings. Supply [the existing Secret](../reference/projects.md#existing-connections) before running `bothy up` or `bothy dev`.

Bothy writes the patch into the generated overlay. A missing or ambiguous target or duplicate variable stops rendering. If you edit the target container during development, restart `bothy dev` to validate it again.

## Helm

Install Helm on your PATH alongside the [usual Bothy tools](../tutorials/getting-started.md#install). On macOS you can use `brew install helm`. Projects without charts can skip this step.

Choose a [local chart](#use-an-existing-chart) or [download a pinned chart](#remote-charts-and-oci) from a Helm repository or OCI registry.

### Use an existing chart

Keep your chart and values files where they are. Suppose your repository looks like this.

```text
shop/
├── .bothy/bothy.yaml
└── deploy/
    ├── storefront/
    │   ├── Chart.yaml
    │   ├── values.yaml
    │   └── templates/
    └── values/
        ├── common.yaml
        └── laptop.yaml
```

Add the following `.bothy/bothy.yaml`. This example assumes the chart exposes a Service on port 80.

```yaml
name: shop
projects:
  web:
    port: 80
    helm:
      chart: ./deploy/storefront
      values:
        - ./deploy/values/common.yaml
        - ./deploy/values/laptop.yaml
```

Bothy resolves all three paths from the project root. Helm loads the chart defaults, then applies each values file in order. Here `laptop.yaml` wins on conflicts. Leave out `values` to use just the chart defaults. If the chart needs dependencies, run `helm dependency build ./deploy/storefront` first. Bothy uses the dependencies on disk.

```sh
bothy doctor
bothy render
bothy up
bothy ports
bothy status
```

`doctor` checks that Helm can render your chart and find the workload and requested TCP ports. `render` previews the manifests. Treat that output as sensitive if your chart renders Secrets. `up` installs a Helm release called `web` in the workspace namespace. Subsequent runs upgrade it. Open the address printed for `web:80`. Run `bothy logs web` to see its output.

Use `bothy dev web` to watch templates and values. For example, change `replicaCount` in `laptop.yaml` if your chart supports it. In another terminal, check `bothy status` for the new replica count. Keep the release name, resource names and Service ports stable during a watch. Restart after changing `bothy.yaml` or its local override unless you [watch the configuration](../reference/cli.md#watch-service-changes).

### Remote charts and OCI

You only need `bothy.yaml` and the values files you want to override. This [working example](../../examples/helm-remote) installs [Podinfo](https://github.com/stefanprodan/podinfo) twice. Keep the project for your preferred source, or run both to compare them.

```yaml
name: remote-demo
projects:
  api:
    port: 9898
    helm:
      repo: https://stefanprodan.github.io/podinfo
      chart: podinfo
      version: "6.7.1"
      values: [values/shared.yaml, values/api.yaml]
  preview:
    ports: [{port: 9898, localPort: 19898}]
    helm:
      chart: oci://ghcr.io/stefanprodan/charts/podinfo
      version: "6.7.1"
      values: [values/shared.yaml, values/preview.yaml]
```

Bothy resolves each values path relative to the [project root](../reference/projects.md#files-and-overrides), even when you run a command from a subdirectory. Omit `values` to use the chart defaults.

Later files override earlier ones. In this example, [shared.yaml](../../examples/helm-remote/values/shared.yaml) sets two replicas and a common colour. Each project’s second file sets one replica and a different message, keeping the shared colour.

From the root of a Bothy checkout, run the following commands.

```sh
cd examples/helm-remote
bothy doctor
bothy render
bothy up
bothy ports
curl http://127.0.0.1:9898/
curl http://127.0.0.1:19898/
```

Use the actual addresses from `bothy ports` if those ports were busy. The two responses should contain `Bothy over HTTPS` and `Bothy over OCI`. Run `bothy dev` and edit `ui.message` in [preview.yaml](../../examples/helm-remote/values/preview.yaml). After the upgrade, repeat the second request in another terminal. Press Ctrl-C to stop watching. Run `bothy down` to stop the workspace.

**Pin the chart separately from the application image.** Set `helm.version` to an exact chart version, such as `"6.7.1"`. To upgrade, change it and run `bothy up` again. For OCI, leave the tag off `helm.chart`. Use the project’s `image` or chart values to change the container image.

Bothy uses [helm pull](https://helm.sh/docs/v3/helm/helm_pull/) for each enabled remote project on `doctor`, `render`, `up` and `dev`. With `--watch-config`, a configuration reload needs registry access for validation and deployment. It checks the package version before deployment and reuses that package during the watch. Editing values does not fetch it again. The next command needs access to the source. An exact version checks chart metadata and cannot guarantee that a publisher has kept the package contents unchanged.

**Private sources.** Authenticate [OCI registries](https://helm.sh/docs/v3/topics/registries/) with `helm registry login HOST`. For a configured Helm repository, use `chart: myrepo/mychart` with `version` and omit `repo`. Bothy uses your Helm configuration. Keep credentials and tokens out of `bothy.yaml`. See [all source forms](../reference/projects.md#helm-settings) for direct archive URLs.

### Build and watch your own image

By default, a chart supplies its own image. To run it by default and switch to local code with `bothy dev web`, add these two fields beside `helm` under `projects.web`.

```yaml
context: ./frontend
build: false
```

Here `frontend/Dockerfile` builds the app. `bothy up` uses the image from the chart. `bothy dev web` builds the Dockerfile, deploys that image through Helm and rebuilds when the source changes. Remove `build: false` to build on `up` too. To pin a published image independently of the values files, set `image: ghcr.io/acme/storefront:1.2.0` on the project.

For these image overrides, the default chart keys are `image.repository` and `image.tag`. If the chart has one string such as `app.image: nginx:stable-alpine`, set `imageKey: app.image` under `helm`. For two nonstandard keys, set `repositoryKey` and `tagKey`. See [all Helm fields](../reference/projects.md#helm-settings) for custom workload names.

### Try the working example

The [example chart](../../examples/helm) deploys Nginx. Its Deployment and Service are both called `web-site`. You still use `web` in Bothy commands.

Start at the root of a Bothy checkout.

```sh
cd examples/helm
bothy doctor
bothy up
bothy ports
bothy dev web
```

Open the printed address before and after starting `dev`. The Nginx welcome page changes to **Hello from Bothy** from [the local site](../../examples/site). Edit `../site/index.html`, save and refresh after the rebuild. Then set `replicaCount: 2` in `values/local.yaml` and check `bothy status`. Press Ctrl-C to stop watching. Run `bothy down` to stop the workspace.

### Release lifecycle

Bothy uses [Skaffold’s Helm deployer](https://skaffold.dev/docs/deployers/helm/) for local and downloaded charts. Each enabled project gets its own release. You can mix charts, overlays and generated services. Bothy checks the workspace label before upgrading or removing a release. A profile change removes chart releases that leave the selection. Stopping `dev` cleans up its releases. `bothy down` uninstalls remaining tracked releases, even if you have moved the config file and run `bothy down -w ID`.

Use trusted, namespace-scoped charts with a Deployment and, for port forwarding, a Service. Avoid cluster-wide resources. Helm hooks can run code. Helm uninstall can remove chart-managed data, including PVCs and Secrets. Bothy’s retention of its own database volumes does not extend to chart resources.

### Patch a development release

Use chart values for environment settings where possible. If the chart lacks those values, set a matching `helm.deployment` and `devPatch.deployment`, then name the exact container. In [examples/helm](../../examples/helm), save this override as `bothy.local.yaml`.

```yaml
projects:
  web:
    helm: {deployment: web-site}
    devPatch: {deployment: web-site, container: storefront}
    env: {MODE: development}
```

Run `bothy render` and check the `storefront` environment. `bothy up` and `bothy dev web` use the same target. [Existing Secret references](../reference/projects.md#existing-connections) work through `connect`. Missing containers and duplicate variables fail before deployment.

This option requires one enabled chart, Helm 3.19 or later in the 3.x series and Skaffold 2.25 or later in the 2.x series. The renderer runs before Skaffold applies images and labels. Bothy leaves chart sources, sidecars and hooks unchanged.

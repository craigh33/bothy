# Existing Kubernetes manifests and Helm

Have a chart? [Use Helm directly](#helm). For plain manifests, use [Kustomize](#kustomize). If you only have a Dockerfile or published image, [let Bothy generate the workload](getting-started.md).

## Kustomize

Point `projects.web.overlay` at a directory containing `kustomization.yaml`. The path starts at the directory containing `bothy.yaml`. A typical project has the following files.

```text
my-app/
├── bothy.yaml
└── deploy/local/
    ├── kustomization.yaml
    ├── deployment.yaml
    └── service.yaml
```

```yaml
# bothy.yaml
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

Name the Deployment, main container and Service `web` to match the project. Use `image: web` in the container as the replacement target. The Service must actually expose port 80 and select your pods. Bothy supplies the namespace, workspace labels, image selection and host forwarding. Put environment, probes, mounts and Service definitions in your manifests. `connect` requires a generated workload. To build locally, replace `image` in `bothy.yaml` with the appropriate `context` and keep the placeholder in the Deployment.

Run `bothy render` and check the image, namespace and Service before `bothy up`.

## Helm

Install Helm on your PATH alongside the [usual Bothy tools](getting-started.md#install). On macOS you can use `brew install helm`. Projects without charts can skip this step.

### Use an existing chart

Keep your chart and values files where they are. Suppose your repository looks like this.

```text
shop/
├── bothy.yaml
└── deploy/
    ├── storefront/
    │   ├── Chart.yaml
    │   ├── values.yaml
    │   └── templates/
    └── values/
        ├── common.yaml
        └── laptop.yaml
```

Add the following `bothy.yaml` at the root. This example assumes the chart exposes a Service on port 80.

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

Bothy resolves all three paths from `bothy.yaml`. Helm loads the chart defaults, then applies each values file in order. Here `laptop.yaml` wins on conflicts. Leave out `values` to use just the chart defaults. If the chart needs dependencies, run `helm dependency build ./deploy/storefront` first. Bothy uses the dependencies on disk.

```sh
bothy doctor
bothy render
bothy up
bothy ports
bothy status
```

`doctor` checks that Helm can render your chart and find the workload and requested TCP ports. `render` previews the manifests. Treat that output as sensitive if your chart renders Secrets. `up` installs a Helm release called `web` in the workspace namespace. Subsequent runs upgrade it. Open the address printed for `web:80`. Run `bothy logs web` to see its output.

Use `bothy dev web` to watch templates and values. For example, change `replicaCount` in `laptop.yaml` if your chart supports it. In another terminal, check `bothy status` for the new replica count. Keep the release name, resource names and Service ports stable during a watch. Restart the command after changing `bothy.yaml` or its local override.

### Build and watch your own image

The configuration above uses the chart’s image. To run it by default and switch to local code with `bothy dev web`, add these two fields beside `helm` under `projects.web`.

```yaml
context: ./frontend
build: false
```

Here `frontend/Dockerfile` builds the app. `bothy up` uses the image from the chart. `bothy dev web` builds the Dockerfile, deploys that image through Helm and rebuilds when the source changes. Remove `build: false` to build on `up` too. To pin a published image independently of the values files, set `image: ghcr.io/acme/storefront:1.2.0` on the project.

For these image overrides, the default chart keys are `image.repository` and `image.tag`. If the chart has one string such as `app.image: nginx:stable-alpine`, set `imageKey: app.image` under `helm`. For two nonstandard keys, set `repositoryKey` and `tagKey`. See [all Helm fields](projects.md#helm-settings) for custom workload names.

### Try the working example

The [example chart](../examples/helm) deploys Nginx. Its Deployment and Service are both called `web-site`. You still use `web` in Bothy commands.

```sh
git clone https://github.com/craigh33/bothy.git
cd bothy/examples/helm
bothy up
bothy ports
bothy dev web
```

Open the printed address before and after starting `dev`. The Nginx welcome page changes to **Hello from Bothy** from [the local site](../examples/site). Edit `../site/index.html`, save and refresh after the rebuild. Then set `replicaCount: 2` in `values/local.yaml` and check `bothy status`. Press Ctrl-C to stop watching.

### Release lifecycle

Bothy uses [Skaffold’s Helm deployer](https://skaffold.dev/docs/deployers/helm/) for local chart directories. Each enabled project gets its own release. You can mix charts, overlays and generated services. Bothy checks the workspace label before upgrading or removing a release. A profile change removes chart releases that leave the selection. Stopping `dev` cleans up its releases. `bothy down` uninstalls remaining tracked releases, even if you have moved the config file and run `bothy down -w ID`.

Use trusted, namespace-scoped charts with a Deployment and, for port forwarding, a Service. Avoid cluster-wide resources. Helm hooks can run code. Helm uninstall can remove chart-managed data, including PVCs and Secrets. Bothy’s retention of its own database volumes does not extend to chart resources.

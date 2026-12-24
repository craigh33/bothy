# Existing Kubernetes manifests and Helm

For a Dockerfile or published image, [let Bothy generate the workload](getting-started.md). Use `overlay` when you need to keep your own Deployment and Service.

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

Bothy has no `helm` project field and does not install or upgrade Helm releases. You can use [helm template](https://helm.sh/docs/helm/helm_template/) to render a chart into an overlay. Bothy then deploys those manifests. Helm release history, hooks, upgrades and rollbacks stay outside this workflow.

### Try it with a new chart

Use an empty directory with Helm 3 installed. This example uses the default chart from `helm create`. The chart overrides give the workload and image the names Bothy expects.

```sh
mkdir -p deploy/local
helm create web
helm template web ./web --skip-tests --no-hooks \
  --set fullnameOverride=web --set image.repository=web \
  --set image.tag=dev --set serviceAccount.create=false \
  > deploy/local/rendered.yaml
cat > deploy/local/kustomization.yaml <<'YAML'
apiVersion: kustomize.config.k8s.io/v1beta1
kind: Kustomization
resources: [rendered.yaml]
YAML
cat > bothy.yaml <<'YAML'
name: chart-demo
projects:
  web:
    image: nginx:stable-alpine
    overlay: ./deploy/local
    port: 80
YAML
```

```sh
bothy render
bothy up
bothy ports
```

Look for a Deployment and Service named `web` and an image of `nginx:stable-alpine`. Open the printed address, then stop the workspace with `bothy down`.

### Adapt an existing chart

Keep the chart and local values in your repository. Substitute your chart path and `-f values.local.yaml` in the template command. The values for names and image repositories depend on your chart. Check the rendered resources against the naming and port rules above.

Render again whenever the chart or values change, then rerun `bothy up`. Keep generated YAML with credentials out of Git. Prefer namespace-scoped Deployments and Services. `bothy down` removes labelled workloads and Services, and can leave other resources behind. Use a dedicated cluster for charts with cluster-wide resources.

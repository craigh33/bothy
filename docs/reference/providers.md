# Choose a Kubernetes cluster

[All docs](../README.md)

Keep `bothy.yaml` portable. Set [`context`](../tutorials/getting-started.md#choose-the-build-context) in YAML to the build directory. Select Kubernetes with `--runtime` or `--context` on the command line.

## Try an existing cluster

[Build Bothy from `main`](../tutorials/getting-started.md#install-with-go) and enable Kubernetes in Docker Desktop. The v0.8.0 release supports managed Kind and Apple Container clusters only. In an empty directory, try a published image.

```sh
bothy providers
kubectl config get-contexts -o name
bothy init --image nginx:stable-alpine --port 80
bothy doctor --runtime docker-desktop
bothy up --runtime docker-desktop
bothy status
bothy ports
```

When `web` is ready, open the address next to `web:80` to see the Nginx welcome page. Run `bothy down` to stop the workspace. The cluster stays running.

For your own app, skip `init` and run the commands from the directory containing `bothy.yaml`. Use the same runtime on `doctor` and `up`.

## Runtime support

`bothy providers --json` lists supported runtimes without probing your machine. New workspaces default to Apple Container if running on macOS, otherwise Kind.

| Choose with | Cluster | How a local build reaches the pods |
| --- | --- | --- |
| `--runtime kind` | Bothy manages Kind on Docker | Skaffold loads images into Kind |
| `--runtime apple` | Bothy manages Apple Container | Native builds use a loopback registry |
| `--runtime docker-desktop` | Existing [Docker Desktop Kubernetes](https://docs.docker.com/desktop/use-desktop/kubernetes/) context `docker-desktop` | Nodes must see the Docker image store |
| `--runtime orbstack` | Existing [OrbStack Kubernetes](https://docs.orbstack.dev/kubernetes/) context `orbstack` | Pods share OrbStack’s Docker images |
| `--runtime minikube` | Running profile `minikube` | Bothy uses [minikube image load](https://minikube.sigs.k8s.io/docs/commands/image/#minikube-image-load) when needed |
| `--context team-dev` | Any named context, implies `--runtime kubeconfig` | Supply `--registry` for builds or use published images |

`doctor`, `render`, `up` and `dev` accept these flags. For managed clusters, `--cluster demo` selects `bothy-demo` instead of `bothy-local`. For existing clusters, override the preset context with `--context`. For example, `bothy dev api --runtime minikube --context sandbox` uses the running Minikube profile `sandbox`.

## Use a team development cluster

Choose a **unique environment per developer**. The same absolute config path and environment produce the same workspace ID, even on different machines.

From a project with published images, substitute your environment, development context and trusted kubeconfig.

```sh
bothy up -e iona --context team-dev --kubeconfig "$HOME/.kube/team.yaml" --published
bothy status -e iona
bothy down -e iona
```

- Bothy leaves kubectl’s current context unchanged. For a new workspace, `--kubeconfig` defaults to `KUBECONFIG`, then `~/.kube/config`. Relative paths start in your current directory.
- `up` and `dev` save the runtime, context, kubeconfig paths and cluster fingerprint. Later commands reuse that target. If the context changes clusters, restore the original mapping before cleanup.
- Before switching targets, stop any watch with Ctrl-C and run `bothy down` for that environment. Use [another environment](dev-config.md#named-environments) for simultaneous runs.

## Build from source

Start Docker. For Docker Desktop and OrbStack, use `docker context show` to check which engine builds your images. Kubernetes must see the same images. For Minikube, install its CLI. Use `imagePullPolicy: IfNotPresent` for local images in Helm or Kustomize.

For a generic context or nodes without local images, choose a registry accessible to your builder and nodes. Configure push and pull credentials separately. For a project named `api`, substitute your context and registry prefix below.

```sh
bothy up -e iona --context team-dev --registry registry.example.com/dev/iona
bothy dev api -e iona --registry registry.example.com/dev/iona
```

Repeat `--registry` **on every invocation** that uses the registry, including `doctor` and `render`. Omit credentials and URL schemes. Only `up` and `dev` build and push. Use `--published` to skip builds when every project has an image or chart image.

## Existing cluster requirements

- Your account needs permission to read and create namespaces, manage the selected workloads and forward ports. Persistent add-ons use the cluster’s default storage class.
- Omit `platform` on published images. Use a managed cluster for `inotify`, `sealed-secrets`, `secrets` or the combination of `lgtm` and `ministack`, which installs a node log collector.
- Review custom overlays and charts before deployment. They can create cluster-wide resources. [Workspace cleanup](dev-config.md#cli-workspaces) retains Bothy’s volumes and secrets but may remove chart-managed data.

For [local cloud services](../guides/cloud-services.md), browse `bothy addons --provider aws`, `bothy addons --provider azure` or `bothy addons --provider gcp`. These run as containers in your chosen workspace.

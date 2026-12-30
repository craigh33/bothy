# Bothy documentation

Bothy runs your application and its dependencies on Kubernetes. Put [`.bothy/bothy.yaml`](projects.md#files-and-overrides) in your application repository. Teammates with [Bothy installed](getting-started.md#install) can then run `bothy up` from that checkout.

These guides follow `main`. Run `bothy version` and [choose the matching guide](getting-started.md#install) before using a new feature.

## Start with what you have

| I have… | Start here |
| --- | --- |
| A Dockerfile or published image | [Set up my project](getting-started.md#configure-your-own-project) |
| Time-series data | [Group order latency by minute with QuestDB](../examples/questdb/README.md) |
| MongoDB transactions or change streams | [Run a local replica set](dev-config.md#local-mongodb) |
| A team MongoDB database | [Read it through an existing Secret](projects.md#existing-mongodb) |
| Docker Desktop Kubernetes, OrbStack, Minikube or another cluster | [Choose a runtime and build images](providers.md) |
| Several services or repositories | [Choose build contexts](getting-started.md#choose-the-build-context) and [switch between source and published images](getting-started.md#work-across-repositories) |
| An existing team preview URL | [View the link without starting a workspace](cli.md#view-a-team-preview) |
| A temporary preview for your team | [Review and share a deployment](cli.md#share-a-temporary-preview) · [Connect a trusted platform](private-previews.md) |
| A Compose file | [Import supported services](dev-config.md#compose-import) |
| Services another team runs | [Declare service ownership](projects.md#service-ownership) |
| A Docker Compose project | [Review and run an isolated Compose project](compose.md) |
| A local HTTP, CloudEvents or Lambda handler | [Replay a JSON fixture](functions.md) |
| A queue consumer | [Run local SQS, Pub/Sub or Azure Queue triggers](queue-triggers.md) |
| Terraform, OpenTofu or Pulumi | [Map a CI export to a local workspace](infrastructure.md) |
| A Skaffold build result from CI | [Pin a worker while rebuilding the API](projects.md#use-a-skaffold-build-result) |
| A team Skaffold configuration | [Preview, deploy or watch selected modules](skaffold.md) |
| A monorepo with team dependencies | [Develop the shop API with a pinned worker and linked Payments](monorepo.md) |
| A disposable CI cluster | [Run the shop in isolated jobs](ci.md) |
| A Helm chart | [Use a local chart](manifests.md#use-an-existing-chart) or [pin an HTTPS or OCI chart](manifests.md#remote-charts-and-oci) |
| Kubernetes manifests | [Use a Kustomize overlay](manifests.md#kustomize) |
| AWS, Google Cloud or Azure dependencies | [Run local cloud services](cloud-services.md) |
| A teammate’s workspace settings | [Import or share a portable preset](cli.md#share-workspace-settings) |
| An existing Bothy setup | [Manage workspaces](observability.md#manage-a-workspace) and [switch services](observability.md#switch-services) in the dashboard |
| A coding agent | [Install the Bothy skill in my project](agents.md) |

Prefer a working example? [Send an email from the welcome API](getting-started.md#run-the-welcome-api), [rebuild a Helm deployment](manifests.md#try-the-working-example) or [compare two remote charts](manifests.md#remote-charts-and-oci). Each walkthrough uses files from [examples](../examples).

## How a workspace fits together

- A **project** is one service under `projects`. For example, `bothy logs api` reads logs for the project named `api`.
- A **workspace** is one running setup for a config path and environment. Two checkouts of the same repository get separate workspaces. Use `bothy list` to find them.
- A **profile** selects which projects run together. Switching profiles changes the current workspace. To keep two setups side by side, start a [named environment](dev-config.md#named-environments) with `bothy up -e preview`.

## Work on an application

- [Bothy Desktop](desktop-install.md) opens the same workspaces on macOS and Linux. [Customise themes, text size and language](desktop-settings.md).
- [Dashboard](observability.md#command-palette) covers project setup, launch options, diagnostics and database tools in `bothy ui`.
- [Command guide](cli.md) covers everyday commands, selecting a workspace and scripting.
- [Project settings](projects.md) lists the fields, defaults and override rules for `bothy.yaml`.
- [Services and operations](dev-config.md) covers databases, brokers, secrets, snapshots and local AWS.
- [Troubleshooting](observability.md#when-a-service-fails) connects symptoms to logs, events, port repairs and metrics.

## Work on Bothy

See [Contributing](../CONTRIBUTING.md), the [package guide](development.md#package-guide) and [macOS signing and cask releases](desktop-release.md). Bothy’s own [Make examples](checkout.md) use `configs/dev.yaml`. You can skip those files when setting up your application.

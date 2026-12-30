# Bothy documentation

[Install Bothy](tutorials/getting-started.md#install) and [run the welcome API](tutorials/getting-started.md#run-the-welcome-api), or [configure your own application](tutorials/getting-started.md#configure-your-own-project). Commit [`.bothy/bothy.yaml`](reference/projects.md#files-and-overrides) so teammates can start the workspace with `bothy up`.

These pages follow `main`. Run `bothy version` to check your CLI, or browse the [v0.9.0 documentation](https://github.com/craigh33/bothy/tree/v0.9.0/docs).

## Start with what you have

| Starting point | Guide |
| --- | --- |
| Multiple repositories or a monorepo | [Choose build contexts](tutorials/getting-started.md#choose-the-build-context) · [Develop an API with a pinned worker and linked service](tutorials/monorepo.md) |
| Docker Compose | [Run a Compose project](guides/compose.md) · [Import services into Kubernetes](reference/dev-config.md#compose-import) |
| Kubernetes | [Choose a cluster](reference/providers.md) · [Helm charts and values](guides/manifests.md#helm) · [Kustomize overlays](guides/manifests.md#kustomize) |
| Skaffold or infrastructure as code | [Skaffold modules](guides/skaffold.md) · [CI build results](reference/projects.md#use-a-skaffold-build-result) · [Terraform, OpenTofu and Pulumi](guides/infrastructure.md) |
| Databases and queues | [Services and operations](reference/dev-config.md) · [MongoDB replica sets](reference/dev-config.md#local-mongodb) · [Existing MongoDB](reference/projects.md#existing-mongodb) |
| Analytics | [Time series with QuestDB](../examples/questdb/README.md) · [A sales pipeline with ClickHouse](../examples/clickhouse/README.md) · [Graph queries with Neo4j](../examples/neo4j/README.md) |
| AWS, Google Cloud or Azure | [Local emulators](guides/cloud-services.md) · [Invoke a function](guides/functions.md) · [Process queue messages](guides/queue-triggers.md) |
| A team deployment | [Service ownership](reference/projects.md#service-ownership) · [Open a team URL](reference/cli.md#view-a-team-preview) · [Share a temporary preview](reference/cli.md#share-a-temporary-preview) |
| Automation | [CI workspaces](guides/ci.md) · [Coding agents](guides/agents.md) |

## Work on an application

A **project** is a service under `projects`. A **workspace** combines a configuration path and an environment. A **profile** chooses which services run together. Use [named environments](reference/dev-config.md#named-environments) to run two copies side by side.

- **Reference** · [Project settings](reference/projects.md) · [Commands](reference/cli.md) · [Portable settings](reference/cli.md#share-workspace-settings)
- **Terminal** · [TUI walkthrough](guides/tui.md) · [Manage a workspace](guides/observability.md#manage-a-workspace) · [Switch services](guides/observability.md#switch-services) · [Troubleshoot](guides/observability.md#when-a-service-fails)
- **Desktop** · [Install on macOS or Linux](desktop/install.md) · [Desktop walkthrough](desktop/install.md#open-a-project) · [Themes, text size and language](desktop/settings.md)

## Work on Bothy

[Contribute](../CONTRIBUTING.md) · [Build, test and find a package](development/contributing.md) · [Run Make examples](development/checkout.md) · [Integrate private previews](development/private-previews.md) · [Release Desktop](development/desktop-release.md)

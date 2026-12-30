<p align="center">
  <img
    src="docs/images/readme-header.jpg"
    alt="Bothy — a stone shelter overlooking a Scottish loch at sunset"
    width="100%"
  />
</p>

# Bothy

> He saw a bothy of wicker woof<br>With bracken and heather for its roof, …

— John Campbell Shairp, [*Glen Desseray*](https://upload.wikimedia.org/wikipedia/commons/b/be/Glen_Desseray_and_other_poems%2C_lyrical_and_elegaic_%28IA_glendesserayothe00shai%29.pdf#page=73), Canto III (Macmillan, 1888), p. 41

In the Scottish hills, a bothy is a simple shelter where walkers can spend the night. Bothy brings your code and the services it depends on under one roof.

Run a project and its dependencies in a local Kubernetes cluster. Build the service you’re changing from its Dockerfile and use published images for the rest. Each workspace gets its own namespace and host ports.

[Documentation](docs/README.md) · [Desktop](docs/desktop/install.md) · [Project settings](docs/reference/projects.md) · [Helm](docs/guides/manifests.md#helm) · [Agent skill](docs/guides/agents.md)

## Quick start

Install [v0.8.0](https://github.com/craigh33/bothy/blob/v0.8.0/docs/getting-started.md) on macOS or Linux with Homebrew, or [build `main`](docs/tutorials/getting-started.md#install-with-go) for the latest features.

```sh
brew tap craigh33/bothy https://github.com/craigh33/bothy
brew install craigh33/bothy/bothy
```

Start Docker or [Apple Container](docs/tutorials/getting-started.md#apple-container). In a new project with a Dockerfile, run `bothy init` once and [check the generated `.bothy/bothy.yaml`](docs/tutorials/getting-started.md#configure-your-own-project). Once the file is in place, start the workspace.

```sh
bothy doctor
bothy up
bothy ports
```

Open the address shown for your service. Run `bothy dev` to watch for changes or `bothy ui` to [inspect logs and events](docs/guides/observability.md). Press Ctrl-C to end a watch. Run `bothy down` to stop the workspace and uninstall its Helm releases.

[Try the welcome API](docs/tutorials/getting-started.md#run-the-welcome-api) · [Command guide](docs/reference/cli.md) · [Contributing](CONTRIBUTING.md) · [Releases](https://github.com/craigh33/bothy/releases) · [Apache 2.0](LICENSE.md)

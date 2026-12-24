<p align="center">
  <img
    src="docs/images/readme-header.jpg"
    alt="Bothy — a stone shelter overlooking a Scottish loch at sunset"
    width="100%"
  />
</p>

# Bothy

Run a project and its dependencies in a local Kubernetes cluster. Build the service you’re changing from its Dockerfile and use published images for the rest. Each project or Git worktree gets its own namespace and host ports.

## Quick start

Install Bothy and its tools with Homebrew on macOS or Linux. You can also [install with Go](docs/getting-started.md#install-with-go).

```sh
brew tap craigh33/bothy https://github.com/craigh33/bothy
brew install craigh33/bothy/bothy
```

Start Docker or [Apple Container](docs/getting-started.md#apple-container), then run these commands in your project. In an empty directory, you’ll get a working Nginx example.

```sh
bothy init
bothy up
```

Open the address Bothy prints. Run `bothy ui` to inspect services and logs. When you’re done, `bothy down` stops the workspace and keeps its data volumes.

## Next steps

- [Work across repositories](docs/getting-started.md#work-across-repositories) and switch between local builds and published images.
- [Add databases and brokers](docs/dev-config.md#managed-services) or [import a Compose file](docs/dev-config.md#compose-import).
- [Run a second environment](docs/dev-config.md#named-environments) with its own database and ports.

[Configuration reference](docs/dev-config.md) · [Checkout examples](docs/checkout.md) · [Releases](https://github.com/craigh33/bothy/releases)

## Why Bothy?

In the Scottish hills, a bothy is a simple shelter where walkers can spend the night. We chose the name because Bothy brings your code and the services it depends on under one roof.

> He saw a bothy of wicker woof<br>With bracken and heather for its roof, …

— John Campbell Shairp, [*Glen Desseray*](https://upload.wikimedia.org/wikipedia/commons/b/be/Glen_Desseray_and_other_poems%2C_lyrical_and_elegaic_%28IA_glendesserayothe00shai%29.pdf#page=73), Canto III (Macmillan, 1888), p. 41

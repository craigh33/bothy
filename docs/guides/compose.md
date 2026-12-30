# Run an existing Compose project

[All docs](../README.md)

Keep your Compose files in place. Create `.bothy/bothy.yaml` at the root of the checkout.

```yaml
name: counter
compose:
  files: [compose.yaml, compose.dev.yaml]
```

List files in the order you pass them to Docker Compose. Bothy resolves these paths from the project root. A configuration with `compose` can also declare `name` and `connections`. Keep Kubernetes projects in a separate configuration.

## Preview the services

Try the [counter example](../../examples/compose) with Docker stopped.

```sh
cd examples/compose
bothy plan
bothy plan --profile tools -e review --json
bothy services --profile tools
```

The default plan selects Redis and the seed job. The `tools` profile adds the inspection job. Add `profiles: [tools]` under `compose` in your [personal override](../reference/projects.md#files-and-overrides) to select it by default. A command-line profile replaces this list. Services without a [Compose profile](https://docs.docker.com/compose/how-tos/profiles/) are always selected.

Open the project in the TUI or Desktop and choose **Review Compose** to run the same check. Each checkout and `-e` environment gets a distinct proposed [Compose project name](https://docs.docker.com/compose/how-tos/project-name/).

## Start locally

Use a trusted project, a local Docker context with a Unix socket and Docker Compose v2 or newer. Check the active context with `docker context show` first. The sample needs neither a Kubernetes cluster nor Skaffold.

```sh
bothy up --profile tools
bothy wait --timeout 60s
bothy status
bothy ports
bothy down
```

In the TUI or Desktop, choose **Start Compose** and stop the workspace from its actions. The CLI and both interfaces share the same state. For a second instance, use `bothy up -e review` and include `-e review` on subsequent commands. Use `bothy list --offline` to find saved workspaces.

For HTTP, CloudEvents and Lambda handlers, [declare a function and replay a JSON fixture](functions.md).

A successful health check reports **Ready**. A job that exits successfully reports **Completed**. A running service without a health check remains **Unverified** and cannot satisfy `bothy wait`. Use `bothy ports --json` for the assigned loopback addresses.

### Supported projects

Start with published images, the default project network, project-scoped named volumes and dynamic loopback TCP ports. Use `depends_on` for job ordering and health checks for readiness. The sample [base file](../../examples/compose/compose.yaml) and [port override](../../examples/compose/compose.dev.yaml) show the complete setup.

Compose evaluates your trusted files and environment during startup. Bothy checks the resolved model in memory before sending it to Docker. Local builds, elevated permissions, host mounts, fixed ports, shared networks, additional configuration sources and unsupported fields block launch. Use your regular Compose workflow for those stacks. Config watching and Kubernetes commands are unavailable in Compose workspaces.

### Connect a team service

For a service named `api`, declare an existing endpoint and select its consumer. Bothy injects the URL into that service at launch. The plan shows the connection name and variable. A variable already defined in Compose blocks startup.

```yaml
name: shop
compose:
  files: [compose.yaml]
  connect: {api: [payments]}
connections:
  payments:
    endpoint: {variable: PAYMENTS_URL, url: https://payments.dev.example.com}
```

Use a credential-free HTTPS address without a query or fragment. The team manages the remote service. Stopping the workspace leaves it untouched.

### Stop and recover

- Stop before changing profiles or relaunching. Bothy checks the Docker context, engine, ownership labels and recorded IDs before stopping containers and removing their network. Named volumes stay on disk and are reused by the same checkout.
- If Docker removes the containers but cannot remove the network, resolve the network error and retry `bothy down`. Bothy remembers the remaining network and retains your named volumes.
- If startup fails, inspect `bothy status` and your Docker project, then run `bothy down` before retrying. Use the original Docker context. If a container was replaced outside Bothy, inspect it in Docker. Bothy refuses to remove it using stale state.
- Keep runtime state private. It records file choices, service names, IDs and ports. The resolved environment is excluded. Docker itself still receives the service environment.

## Explore local data

- [ClickHouse](../../examples/clickhouse/README.md) maintains sales totals as orders arrive. Use `bothy wait` to check SQL readiness and query from inside the container.
- [Neo4j](../../examples/neo4j/README.md) links products bought together. Use Cypher Shell inside the container to query the graph.
- [QuestDB](../../examples/questdb/README.md) groups order latency by minute. Use `bothy ports --json` to find its local HTTP endpoint.

All three examples retain data in project-scoped volumes across `bothy down` and `bothy up`.

## Read the report

`compose.findings` identifies the file by its position, starting at 1. Bothy checks every layer and includes disabled services. The review is conservative. A later override can change an earlier finding.

| Finding | What to review |
| --- | --- |
| Fixed or public port | Bind to `127.0.0.1` and let Docker choose a free host port. |
| `container_name` | Let Compose assign the name so two checkouts can run together. |
| Shared volume or network | Check external resources and explicit names. A [custom volume name](https://docs.docker.com/reference/compose-file/volumes/) can outlive a project and be shared across checkouts. |
| Host mount or elevated access | Check the files, devices and host permissions a service can use. |

This is a static inspection. It reads only listed files, leaves variables unexpanded and excludes environment values, commands and image references from the report. It does not contact Docker or resolve includes. The final merged configuration, engine and existing resources still need verification.

To generate a Kubernetes project from a simple Compose file, see [Compose import](../reference/dev-config.md#compose-import).

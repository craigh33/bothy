# Review an existing Compose project

Keep your Compose files in place. Create `.bothy/bothy.yaml` at the root of the checkout.

```yaml
name: counter
compose:
  files: [compose.yaml, compose.dev.yaml]
```

List files in the order you pass them to Docker Compose. Bothy resolves these paths from the project root. A configuration with `compose` uses just `name` and `compose`. Keep Kubernetes projects in a separate configuration.

## Preview the services

Try the [counter example](../examples/compose) with Docker stopped.

```sh
cd examples/compose
bothy plan
bothy plan --profile tools -e review --json
bothy services --profile tools
```

The default plan selects Redis and the seed job. The `tools` profile adds the inspection job. Add `profiles: [tools]` under `compose` in your [personal override](projects.md#files-and-overrides) to select it by default. A command-line profile replaces this list. Services without a [Compose profile](https://docs.docker.com/compose/how-tos/profiles/) are always selected.

Open the project in the TUI or Desktop and choose **Review Compose** to run the same check. Each checkout and `-e` environment gets a distinct proposed [Compose project name](https://docs.docker.com/compose/how-tos/project-name/).

## Read the report

`compose.findings` identifies the file by its position, starting at 1. Bothy checks every layer and includes disabled services. The review is conservative. A later override can change an earlier finding.

| Finding | What to review |
| --- | --- |
| Fixed or public port | Bind to `127.0.0.1` and let Docker choose a free host port. |
| `container_name` | Let Compose assign the name so two checkouts can run together. |
| Shared volume or network | Check external resources and explicit names. A [custom volume name](https://docs.docker.com/reference/compose-file/volumes/) can outlive a project and be shared across checkouts. |
| Host mount or elevated access | Check the files, devices and host permissions a service can use. |

This is a static inspection. It reads only listed files, leaves variables unexpanded and excludes environment values, commands and image references from the report. It does not contact Docker or resolve includes. The final merged configuration, engine and existing resources still need verification.

For now, start an existing stack with your usual Compose commands. To generate a Kubernetes project from a simple Compose file, see [Compose import](dev-config.md#compose-import).

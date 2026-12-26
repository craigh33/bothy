# Bothy command guide

Run these commands from a directory containing `bothy.yaml` or one of its children. [Create the file](getting-started.md#configure-your-own-project) if you need one. The examples use a workspace named `shop` and a project named `api`. Substitute your own names.

## Start and check

```sh
bothy doctor
bothy up
bothy status
bothy ports
```

`doctor` checks the configured projects and local tools. `up` creates or reuses a cluster and leaves the services running. Check that replicas are ready and use the **actual address** beside each service in `ports`. A busy host port gets a different assignment.

To inspect manifests first, run `bothy render`. Keep its output private if it contains Secrets. Remote charts need registry or repository access for both `doctor` and `render`.

Use `bothy addons` to see local services and ports. Filter by [cloud provider](cloud-services.md) with `bothy addons --provider gcp`, `--provider azure` or `--provider aws`. Add `--json` for client settings and Secret key names.

## Change a service

| Goal | Command | Effect |
| --- | --- | --- |
| Watch the configured builds | `bothy dev` | Keep this terminal open. Use a second one for requests and logs. |
| Work on the API | `bothy dev api` | Builds the API locally and uses published images for other image-backed services. Source-only dependencies still build. |
| Run a subset | `bothy up --profile frontend` | Selects the [configured profile](projects.md#top-level-keys) in this workspace. |
| Run published images once | `bothy up --published` | Each selected service needs a published image or a chart that provides one. |
| Remember a source | `bothy use local api` | Applies on the next `up` or `dev`. Use `published` to pull or `default` to follow the file again. |

`up` takes no service names. Use a profile to choose the set of services. For a chart without a local build, `bothy dev api` watches [chart files and local values](manifests.md#helm). Restart the watch after editing `bothy.yaml`.

## Find the right workspace

```sh
bothy list --json
bothy up -e preview
bothy ports -w shop@preview --json
bothy down -w shop@preview
```

Here `preview` gets its own namespace, database and ports. The last command stops only that environment. For duplicate names, copy the ID from `bothy list` and use `-w ID`.

- `-f path/to/team.yaml` selects a file. Combine it with `-e NAME` to choose an environment. Use `-w` on its own to select a saved workspace from anywhere.
- `bothy providers` lists [runtimes and build options](providers.md#runtime-support). Try `bothy up --runtime orbstack` or `bothy up --context team-dev --published -e iona`. Use the same target flags for `doctor` and `render` before launch.
- `up` and `dev` remember the cluster for this workspace. Repeat [`--registry PREFIX`](providers.md#build-from-source) each time you want to push a build.

If a workspace file is unreadable, `bothy list --json` still prints healthy workspaces and reports the affected path on stderr. Use `-w ID` and `api.shop.<id>.localhost` while short names are unavailable. Bothy can reuse forwards it verifies, but cannot reserve new ports until you fix the file permissions or restore the affected `state.json` from backup.

## Inspect and troubleshoot

Open `bothy ui` for the [interactive dashboard](observability.md). For a terminal or a script, start with the following checks.

```sh
bothy status --json
bothy ports --json
bothy events --warnings
bothy logs api --tail 50 --follow=false
```

`ports --json` maps service ports to host addresses, for example `{"api:8080":"127.0.0.1:51923"}`. Use the returned address for host requests. Services inside the workspace call `api:8080` directly.

| Symptom | Next step |
| --- | --- |
| Container restarted | `bothy logs api --previous --tail 50 --follow=false` |
| Forward dropped after `up` | `bothy ports --repair`, then check the new address |
| Service is slow | `bothy status --metrics` or [inspect resource usage](observability.md#read-cpu-and-memory) |
| Need a shell | `bothy shell api` if the image contains `sh` |
| Need a database client | `bothy db connect shop` for the PostgreSQL database named `shop`. [Snapshot it](dev-config.md#postgresql-snapshots) before replacing data. |

## Stop

Press Ctrl-C to end a `dev` watch. Run `bothy down` before switching clusters or runtimes, even after a failed launch or an ended watch. You can retry `up` or `dev` on the same cluster without stopping first. Bothy keeps its own persistent volumes and secrets. [Uninstalling Helm releases](manifests.md#release-lifecycle) can also delete chart-managed data.

Run `bothy --help` for the command list and `bothy COMMAND --help` for flags in your installed version.

[Documentation](README.md) · [Project settings](projects.md) · [Services and operations](dev-config.md)

# Bothy command guide

[All docs](../README.md)

Run these commands from a directory containing `.bothy/bothy.yaml` or `bothy.yaml` or one of its children. [Create the file](../tutorials/getting-started.md#configure-your-own-project) if you need one. The examples use a workspace named `shop` and a project named `api`. Substitute your own names.

## Docker Compose

For a [Compose workspace](../guides/compose.md), use `bothy plan`, `bothy up`, `bothy wait`, `bothy status`, `bothy ports` and `bothy down`. Start with `--profile NAME` to override the configured profiles. Stop before changing the selection.

Run `bothy invoke receipts events/order.json --json` to [replay a fixture](../guides/functions.md) against a function enabled at launch. Omit `--json` for just the response body or the status of an empty response.

For a [local queue trigger](../guides/queue-triggers.md), run `bothy publish receipts events/order.json` and `bothy listen receipts`. Use `bothy listen receipts --once --json` to process at most one message.

## Import infrastructure

Use `bothy infra import environment.json --json` to [review an export](../guides/infrastructure.md) or `bothy infra undo` to review the previous one. Repeat with `--apply REVIEW_ID` to save it. Launch separately.

## Preview a launch offline

From your application checkout, review the next `up` before starting anything.

```sh
bothy plan
bothy plan -e preview --runtime kind --json
bothy list --offline --json
```

`plan` reads the project, its local override, saved service switches and source choices. It shows the selected cluster and namespace, builds, jobs, add-ons and possible removals. Use the same target, profile and `--published` flags you intend to pass to `up`. On a new Mac workspace, `auto` means the choice between Apple Container and Kind needs a live check.

JSON schema version 1 reports `actions`, `permissions`, `unknowns`, `missingTools` and `blockers`. A successful preview can still have blockers. Tool discovery only checks PATH. The preview omits environment values, build commands, chart URLs and credentials. Project and cluster names remain visible.

Both commands finish without running tools, fetching charts, creating state or contacting clusters. Offline inventory shows saved phases and config paths. Readiness stays unknown. Run `bothy doctor` when ready for connected checks.

## Isolate CI jobs on a shared cluster

Choose a unique attempt ID per job and retry. Use 1–36 lowercase letters, digits or internal hyphens. For example, combine a run number, a retry number and the job name.

```sh
attempt="build-482-2-api"
bothy plan --attempt "$attempt" --context team-ci --published --json
bothy up --attempt "$attempt" --context team-ci --published
bothy wait --attempt "$attempt" --timeout 2m --json
bothy status --attempt "$attempt" --json
bothy ports --attempt "$attempt" --json
bothy down --attempt "$attempt"
```

Keep the checkout, kubeconfig and private `BOTHY_HOME` for the whole job. An attempt needs an existing context and permission to create and read a namespace. It has its own environment and cannot use `-e`, `-w`, `--agent`, `dev` or port repair. The offline plan shows the attempt, workspace ID and namespace. A fresh launch refuses to adopt an existing namespace.

Bothy records the cluster endpoint, namespace UID and a fresh ownership label. A replaced namespace or lost state prevents cleanup. Run `down` in the job’s cleanup step. It removes owned workloads and Helm releases and retains the namespace, volumes and secrets. Arrange separate retention and namespace cleanup with the cluster operator. Commands already running can finish between checks. Apply namespace access controls on the cluster.

## Review a project for agent use

```sh
bothy trust status --runtime kind --json
bothy trust grant --runtime kind
bothy trust revoke
```

Review the project code and the proposed actions first. A developer grants approval by typing the displayed code in the controlling terminal. Use the same environment, runtime, cluster, profile and image flags as the intended launch. Only managed Kind and Apple Container targets are eligible.

Approval covers this Git repository, config, revision, file contents and launch scope. A linked worktree can reuse it with its own namespace when those inputs match. Changes to code, ignored files, local overrides, switches or permissions may require another review. Run `trust status` to compare requests. Revocation covers every matching worktree.

Review uses system Git and reads regular files across the checkout, including untracked and ignored files. Keep local build contexts, values and other directly referenced inputs inside the checkout. Symlinks are unsupported. Bothy stores approvals privately under the OS account’s `.bothy-approvals` directory, independently of `BOTHY_HOME`. Changing the state directory requires review.

### Run under an existing approval

```sh
bothy up --agent --runtime kind
bothy wait --agent --timeout 2m --json
bothy status --agent --json
bothy ports --agent --json
bothy restart --agent api
bothy down --agent
```

Use `--agent` on **each** automated command. Reuse the approved flags on `up`. Other commands require a workspace started with the same approval. They use the saved target and launch settings. Only deployed, enabled projects can restart. `down` uninstalls workspace Helm releases and removes owned workloads. Changes to the checkout or permissions and revocations stop the next checked step. Review the new request with `trust status`. If a launch has already made changes, inspect its state before continuing or running `down` manually.

Agent mode excludes `dev`, watchers, port repair, external clusters and environment overrides that redirect cluster setup, Helm or Skaffold. End existing development sessions manually. Review assumes trusted local tools, engine configuration, credentials and published dependencies. A command already running can finish before Bothy checks again.

Only commands carrying `--agent` enforce approvals. Builds, hooks and external tools can run arbitrary code. Restrict the agent’s shell and filesystem privileges separately.

## View a team preview

From the checkout with a [configured team preview](projects.md#team-preview-links), run the following commands.

```sh
bothy preview api
bothy preview api --json
bothy preview api --open
```

The default and JSON views work offline. Missing details appear as unknown. The HTTPS link points to a team deployment separate from the service running in your workspace.

**Open** asks you to confirm the address in an interactive terminal. You can also press `o` for the selected service in the TUI or choose **Actions → Open team preview** in Desktop. Check the URL, owner, revision, audience and expiry before continuing. Bothy rejects expired or changed links. Your browser handles sign-in.

For automation, `actions.open` means the link can be reviewed. Supplied metadata has `source: configuration`, `verified: false` and `expired: null` when no expiry was supplied. A removed link returns `unavailable`.

To detach, remove the entry or set `preview: null`. Viewing, detaching and running `bothy down` leave the team’s route untouched.

## Share a temporary preview

**Share** needs a platform-managed broker at `/var/run/bothy/preview.sock` and an eligible deployment of a Bothy-managed project. You can request a preview without a configured team URL. The project cannot select a broker, widen access or set the deadline.

From the registered checkout, request the platform’s proposal for `api`.

```sh
bothy preview api --share --json
```

This explicit request contacts the broker. JSON mode only reviews. `outcome: review` includes the proposed URL, deployment target, owner, inherited audience, revision and expiry. `published: false` means the command made no route changes. A missing broker or denied request returns `denied` and exits unsuccessfully. `actions.share` in an offline report indicates local availability only.

To publish, request a fresh review in one client and verify every field.

| Client | Request | Confirm or cancel |
| --- | --- | --- |
| Terminal | `bothy preview api --share` | Type `share api` or press Enter to cancel. |
| TUI | Press `:`, choose **Share preview**, select the project and press Enter. | Press `y` to publish or Esc to cancel. |
| Desktop | Select the project, then **Actions → Share preview**. | Choose **Publish** or **Cancel**. |

The platform checks the attempt again when you confirm. It enforces expiry even after you close Bothy.

- **Published** gives you the active URL.
- **Pending** means the gateway is still preparing the route. Wait a moment, then choose **Share** again. Review and confirm the same attempt to activate it. JSON review alone cannot activate a route.
- **Unknown** means the reply was lost or timed out. The route may be live. Check with your platform team before retrying.
- **Denied** includes a changed or expired proposal. Request a fresh review before continuing.

## Start and check

```sh
bothy doctor
bothy up
bothy status
bothy ports
```

`doctor` checks the configured projects and local tools. `up` creates or reuses a cluster and leaves the services running. Check that replicas are ready and use the **actual address** beside each service in `ports`. A busy host port gets a different assignment.

To inspect manifests first, run `bothy render`. Keep its output private if it contains Secrets. Remote charts need registry or repository access for both `doctor` and `render`.

Use `bothy addons` to see local services and ports. Filter by [cloud provider](../guides/cloud-services.md) with `bothy addons --provider gcp`, `--provider azure` or `--provider aws`. Add `--json` for client settings and Secret key names.

## Change a service

| Goal | Command | Effect |
| --- | --- | --- |
| Watch the configured builds | `bothy dev` | Keep this terminal open. Use a second one for requests and logs. |
| Work on the API | `bothy dev api` | Builds the API locally and uses published images for other image-backed services. Enabled source-only projects still build. |
| Run a subset | `bothy up --profile frontend` | Selects a [configured group](projects.md#top-level-keys). `up` takes no service names. |
| Preview the selection | `bothy services --profile frontend --json` | Lists [service owners](projects.md#service-ownership). Enabled state, overrides and image source apply to Bothy-managed projects. Omit `--profile` for the default selection or `--json` for a table. |
| Change the selection | `bothy disable web` or `bothy enable web api` | Saves switches for this workspace across profiles and launches. |
| Restore defaults | `bothy services --reset web` | Clears the named switches. Omit the names to clear all switches. Saved sources stay intact. |
| Run published images once | `bothy up --published` | Each selected service needs a published image or a chart that provides one. |
| Remember a source | `bothy use local api` | Applies on the next `up` or `dev`. Use `published` to pull or `default` to follow the file again. |

`bothy services` previews the next `up` without contacting a cluster. Use `bothy status` to see what is running. Keep at least one project enabled for a launch or reload. Running `bothy dev api` keeps `api` enabled for that session even if you disable it.

## Share workspace settings

Use a preset to give a teammate the same starting point before either of you runs a cluster. Start in the [two-service project](../tutorials/getting-started.md#share-code-across-services) with Git and a credential-free HTTPS or Git SSH `origin`. These commands need a [build from source](../tutorials/getting-started.md#install-with-go).

### Export from your checkout

```sh
bothy disable web -e work
bothy use local api -e work
bothy settings export backend -e work --profile frontend
```

Check the diff, then repeat the last command with the displayed `--apply` argument. The optional library lives at `~/.bothy/library.yaml` by default. See [personal dotfiles and XDG precedence](projects.md#files-and-overrides). Use `--library ./team.yaml` on both calls for a separate file you can share. Inspect the whole file before sharing it, including other presets and repository names.

```yaml
version: 1
workspaces:
  backend:
    repository: https://example.org/team/shop
    config: .bothy/bothy.yaml
    environment: work
    profile: frontend
    services: {web: false}
    sources: {api: local}
```

### Import in a second checkout

Copy the library to the same dotfile location or pass `--library FILE`. Open the same repository and config path. Use `-f` for a nested file and `-e` for the matching environment. Bothy checks local Git metadata without fetching or cloning.

```sh
bothy settings import backend -e work
bothy settings import backend -e work --apply REVIEW_ID
bothy plan -e work
```

Replace `REVIEW_ID` with the value from the import preview. Check that the API builds locally and the web app is disabled. Run `bothy up -e work` separately when ready. Credentials, cluster targets, approvals, attachments, data and runtime ownership stay local.

- Existing local choices win. Use `bothy services --reset web -e work` or `bothy use default api -e work` to fall back to imported defaults. Explicit launch flags still apply for one invocation.
- Import takes a snapshot. Repeat it to review edits to the library. Preview `bothy settings undo -e work` to swap back to the previous defaults. Stop an active development watch before applying.
- In Desktop or the `bothy ui` command palette (`:`), choose **Export settings**, **Import settings** or **Undo import**. Each shows the diff before saving.
- For scripts, add `--json`. Schema version 1 includes `changes`, any local choices `kept`, and `reviewId`. A stale review fails. An identical import has an empty `changes` list.

## Watch service changes

By default, `dev` watches application sources and [chart files](../guides/manifests.md#helm). Configuration edits and switches take effect on the next `up` or `dev`. Add `--watch-config` to reload `bothy.yaml`, its [local override](projects.md#files-and-overrides) and workspace switches during development.

Use trusted files. A reload can run new builds and newly activated [jobs](projects.md#jobs), [uninstall Helm releases](../guides/manifests.md#release-lifecycle) and briefly interrupt port forwards.

**Terminal 1** — From the [two-service project](../tutorials/getting-started.md#share-code-across-services), start the `frontend` profile in a separate environment.

```sh
bothy dev --watch-config --profile frontend -e preview
```

**Terminal 2** — In the same directory, wait for both services to be ready, then switch off the web app.

```sh
bothy disable web -e preview
bothy services --profile frontend -e preview
```

The preview shows `web` disabled. After the reload, check that `api` is still running and restore `web` from the profile.

```sh
bothy status -e preview
bothy services --reset web -e preview
```

To [switch services in the dashboard](../guides/observability.md#switch-services), run `bothy ui -e preview` and press `t`. Space toggles a project and Enter saves the selection.

If you see `Config reload skipped`, the current watch continues. Correct the file or switches and save again. A deployment failure after validation can leave partial changes. Check `bothy events -e preview --warnings`, fix the problem and rerun the watch if it exited.

To finish, press Ctrl-C in terminal 1 and run `bothy down -e preview`.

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

Open `bothy ui` and press `a` to [start, stop, restart or watch a workspace](../guides/observability.md#manage-a-workspace). Press `:` to [run commands in the dashboard](../guides/observability.md#command-palette). For scripts, start with the following checks.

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
| Can the API call Payments? | [Check application access](projects.md#team-endpoints) with `bothy check api billing --json`. |
| Forward dropped after `up` | `bothy ports --repair`, then check the new address |
| Service is slow | `bothy status --metrics` or [inspect resource usage](../guides/observability.md#read-cpu-and-memory) |
| Need a shell | `bothy shell api` if the image contains `sh` |
| Need a database client | `bothy db connect shop` for the PostgreSQL database named `shop`. [Snapshot it](dev-config.md#postgresql-snapshots) before replacing data. |

## Inspect a linked deployment

Start with [service ownership](projects.md#service-ownership). Check the team context, namespace, Deployment and container in `external.payments`. Use a trusted kubeconfig file. Kubernetes can run credential plugins declared in that file.

```sh
bothy attach payments --context team-dev --kubeconfig "$HOME/.kube/team.yaml"
bothy status payments --metrics --json
bothy logs payments --tail 50 --follow=false
bothy events payments --warnings
bothy detach payments
```

You can attach before `up`. Bothy reads that Deployment by name. Ordinary `status` and `events` stay in the managed workspace. Logs select the configured container in one pod. Events cover the Deployment itself. Optional metrics sum that container across pods matching the Deployment’s labels. If metrics are unavailable or denied, health remains visible.

The local attachment in `~/.bothy-links` records the target, Deployment UID, kubeconfig path and file digest. Review and attach again if the file, target or Deployment identity changes. `detach` forgets the attachment offline. Stop an existing log stream with Ctrl-C. Stopping or restarting the workspace leaves the team deployment and its forwards alone.

## Stop

Press Ctrl-C to end a foreground `dev` watch. `bothy down` also stops an active watcher, including one started from the dashboard. Run `bothy down` before switching clusters or runtimes, even after a failed launch or an ended watch. You can retry `up` or `dev` on the same cluster without stopping first. Bothy keeps its own persistent volumes and secrets. [Uninstalling Helm releases](../guides/manifests.md#release-lifecycle) can also delete chart-managed data.

Run `bothy --help` for the command list and `bothy COMMAND --help` for flags in your installed version.

[Documentation](../README.md) · [Project settings](projects.md) · [Services and operations](dev-config.md)

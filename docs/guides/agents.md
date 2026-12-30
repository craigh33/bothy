# Use Bothy with a coding agent

[All docs](../README.md)

The [Bothy skill](../../.agents/skills/bothy/SKILL.md) helps a coding agent inspect an application, write `bothy.yaml` and diagnose a workspace. Bothy runs without an AI account or model. The skill gives instructions to an external agent.

[Install Bothy](../tutorials/getting-started.md#install) and use the skill from the matching release. For the Homebrew CLI, use the [v0.9.0 skill](https://github.com/craigh33/bothy/tree/v0.9.0/.agents/skills/bothy). Check `bothy version` and `bothy --help` on the machine where the agent runs.

## Permissions and data

Your agent may send files and command output to its provider. Check its permissions and retention settings before sharing a checkout. Exclude credentials, kubeconfigs, private overrides and database dumps. Logs and rendered manifests can contain secrets. Request a redacted summary.

- **Config review.** Start with [`bothy plan --json`](../reference/cli.md#preview-a-launch-offline) to check the next launch offline. Review the target, actions, permissions and blockers. `bothy render` and `bothy doctor` can download remote charts.
- **Diagnosis.** `bothy list --offline --json` finds saved workspaces without querying clusters. Its output includes paths and names. For a live check of one authorised workspace, use `bothy status -f bothy.yaml -e preview --json` with the intended file and environment.
- **Changes.** Specify which builds, chart hooks, registry pushes and workspace operations you authorise. A config watch can apply later edits. Stopping a workspace can uninstall Helm releases and remove chart-managed data.

## Add it to one project

In the example below, `bothy/` and your application are sibling checkouts. Review the skill in the Bothy checkout first. Run these commands from **your application root**.

```sh
mkdir -p .agents/skills
test ! -e .agents/skills/bothy && cp -R ../bothy/.agents/skills/bothy .agents/skills/
```

This leaves any existing copy alone. Commit the copied directory to share it with teammates. When upgrading Bothy, compare the copy with the version in the checkout and review changes before updating it.

Start a new [Codex session](https://learn.chatgpt.com/docs/build-skills) in the application and select `$bothy`. Other [Agent Skills](https://agentskills.io/specification) clients can use the same `SKILL.md` in their supported skills directory.

## Approve an unattended local run

From your application checkout, inspect the plan and [review the exact launch](../reference/cli.md#review-a-project-for-agent-use). This example uses the default environment on local Kind.

```sh
bothy plan --runtime kind --json
bothy trust status --runtime kind --json
bothy trust grant --runtime kind
```

Review the code, builds, hooks and cleanup scope before entering the confirmation code yourself. A matching Git worktree can reuse approval with its own workspace. Changes to the revision, checkout contents or permissions require review.

Ask the agent to run the following sequence only when `approved` is true. Keep `--agent` on each command so Bothy rechecks the grant.

```sh
bothy up --agent --runtime kind
bothy wait --agent --timeout 2m --json
bothy ports --agent --json
```

Use `bothy down --agent` for authorised cleanup. To withdraw approval for matching worktrees, run `bothy trust revoke` yourself. Revocation blocks later checked steps. It leaves running workloads in place.

Approval only covers managed Kind or Apple Container workspaces. It cannot restrict an agent's shell. Limit the agent's tool access separately.

## Try it

**Set up a project**

> Use $bothy to inspect our Dockerfiles and add bothy.yaml for the API and PostgreSQL. Check the build context and connection variables. Stay offline and leave the workspace stopped.

**Use an existing chart**

> Use $bothy to run our chart in deploy/api on local Kind with values/common.yaml and values/local.yaml in that order. Wait for readiness and show me the forwarded address.

**Diagnose an existing workspace**

> Use $bothy to inspect only this checkout’s preview environment on local Kind. The API is restarting. Summarise previous logs and warning events without changing the workspace.

The agent should tell you which workspace it selected, what it changed and what it verified.

[Documentation](../README.md) · [Command guide](../reference/cli.md) · [Project settings](../reference/projects.md)

# Use Bothy with a coding agent

The [Bothy skill](../.agents/skills/bothy/SKILL.md) helps a coding agent inspect an application, write `bothy.yaml` and diagnose a workspace. Bothy runs without an AI account or model. The skill gives instructions to an external agent.

Use the CLI and skill from [the same checkout of `main`](getting-started.md#install-with-go). On the machine where the agent runs, check `bothy version` and `bothy --help`. Homebrew’s v0.8.0 lacks commands such as `bothy providers`, `bothy services` and `bothy wait`.

## Permissions and data

Your agent may send files and command output to its provider. Check its permissions and retention settings before sharing a checkout. Exclude credentials, kubeconfigs, private overrides and database dumps. Logs and rendered manifests can contain secrets. Request a redacted summary.

- **Config review.** Start with [`bothy plan --json`](cli.md#preview-a-launch-offline) to check the next launch offline. Review the target, actions, permissions and blockers. `bothy render` and `bothy doctor` can download remote charts.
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

## Try it

**Set up a project**

> Use $bothy to inspect our Dockerfiles and add bothy.yaml for the API and PostgreSQL. Check the build context and connection variables. Stay offline and leave the workspace stopped.

**Use an existing chart**

> Use $bothy to run our chart in deploy/api on local Kind with values/common.yaml and values/local.yaml in that order. Wait for readiness and show me the forwarded address.

**Diagnose an existing workspace**

> Use $bothy to inspect only this checkout’s preview environment on local Kind. The API is restarting. Summarise previous logs and warning events without changing the workspace.

The agent should tell you which workspace it selected, what it changed and what it verified.

[Documentation](README.md) · [Command guide](cli.md) · [Project settings](projects.md)

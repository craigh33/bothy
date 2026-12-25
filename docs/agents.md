# Use Bothy with a coding agent

The [Bothy skill](../.agents/skills/bothy/SKILL.md) helps a coding agent inspect an application, write `bothy.yaml` and diagnose a running workspace. Install the [Bothy CLI](getting-started.md#install) on the machine where the agent runs commands. The skill contains instructions only.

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

> Use $bothy to inspect our Dockerfiles and add bothy.yaml for the API and PostgreSQL. Verify the build context and connection variables. Render the manifests without starting a cluster.

**Use an existing chart**

> Use $bothy to run our chart in deploy/api with values/common.yaml and values/local.yaml in that order. Check the Service port and show me the address.

**Diagnose an existing workspace**

> Use $bothy to find this checkout’s preview environment. The API is restarting. Check the previous logs and warning events without changing the workspace.

The agent should tell you which workspace it selected, what it changed and what it verified. Review the generated configuration before starting unfamiliar builds or Helm hooks. Keep credentials, logs and rendered Secrets out of commits.

[Documentation](README.md) · [Command guide](cli.md) · [Project settings](projects.md)

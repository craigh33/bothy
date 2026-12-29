# Run a team Skaffold pipeline

With `bothy up` and `bothy dev`, Bothy generates the Skaffold pipeline and owns workspace services, forwards and cleanup. To consume an image your CI already built, [pin its digest](projects.md#use-a-skaffold-build-result).

Use `bothy skaffold` to run a team's existing deployment independently. Skaffold owns its rollout, forwards and cleanup. Ordinary workspace commands leave it alone. To inspect a deployment that is already running, [attach it read-only](cli.md#inspect-a-linked-deployment).

## Select a pipeline

Put [`bothy.yaml`](../examples/team-skaffold/bothy.yaml) beside your [`skaffold.yaml`](../examples/team-skaffold/skaffold.yaml). You can use this on its own or alongside `projects`.

```yaml
skaffold:
  catalog:
    file: skaffold.yaml
    modules: [web]
    profile: local
    context: kind-bothy-local
    namespace: team-catalog
```

From the Bothy repository, preview the example without tools or a cluster.

```sh
cd examples/team-skaffold
bothy skaffold plan catalog --json
```

The `web` module requires `network`. The `local` profile forwards the catalog Service. Review the host hook in the file before enabling it. The plan shows its stage and location without printing its command.

## Deploy once or watch

Use a trusted checkout and one trusted kubeconfig for a disposable cluster. Match the configured context and choose a dedicated namespace. The example assumes an existing Kind cluster named `bothy-local` and an unused namespace. Create the namespace once.

```sh
export KUBECONFIG="$(mktemp -d)/catalog.yaml"
kind export kubeconfig --name bothy-local --kubeconfig "$KUBECONFIG"
kubectl --context kind-bothy-local create namespace team-catalog
bothy skaffold run catalog --context kind-bothy-local --kubeconfig "$KUBECONFIG" --allow-hooks
kubectl --context kind-bothy-local -n team-catalog get deployment/catalog
bothy skaffold delete catalog --context kind-bothy-local --kubeconfig "$KUBECONFIG" --allow-hooks
```

`run` leaves the deployment in place. Use the same checkout, inputs, kubeconfig and Bothy home for `delete`. Bothy checks the saved run and resource labels before invoking Skaffold. If a deployment fails, clean up the partial run before retrying. A changed target or replaced resource needs manual review.

```sh
bothy skaffold dev catalog --context kind-bothy-local --kubeconfig "$KUBECONFIG" --allow-hooks
```

Open the loopback URL printed by Skaffold, usually [localhost:18080](http://127.0.0.1:18080). Edit the greeting in `web.yaml` and refresh. Ctrl-C stops the watch and asks Skaffold to remove its resources. The namespace remains. Restart the watch to pick up changes to the pipeline or profile.

## Supported inputs

- Use `skaffold/v4beta13` with named modules. [Dependencies](https://skaffold.dev/docs/design/config/#configuration-dependencies) must use `requires[].configs` in the same file. Choose one optional profile for port forwarding. Automatic profile activation is disabled.
- Use `manifests.rawYaml` with local files beneath the pipeline directory, published images and `deploy.kubectl`. Resources must be named Deployments, Services or Jobs in the team namespace. Only loopback Service forwards are supported.
- Review every manifest edit and [host hook](https://skaffold.dev/docs/lifecycle-hooks/). Hooks execute on your machine and require `--allow-hooks`. Use namespace-scoped credentials. Agent mode, remote imports, build definitions, chart deployers, profile patches and Skaffold environment overrides are unsupported.
- Schedule a migration or consumer in one pipeline only. The [shop example](ci.md) tests a failed migration attempt, a duplicate order and a single worker.

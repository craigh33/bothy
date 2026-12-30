# Run a team Skaffold pipeline

[All docs](../README.md)

With `bothy up` and `bothy dev`, Bothy generates the Skaffold pipeline and owns workspace services, forwards and cleanup. To consume an image your CI already built, [pin its digest](../reference/projects.md#use-a-skaffold-build-result).

Use `bothy skaffold` to run a team's existing deployment independently. Skaffold owns its rollout, forwards and cleanup. Ordinary workspace commands leave it alone. To inspect a deployment that is already running, [attach it read-only](../reference/cli.md#inspect-a-linked-deployment).

## Select a pipeline

Put [`bothy.yaml`](../../examples/team-skaffold/bothy.yaml) beside your [`skaffold.yaml`](../../examples/team-skaffold/skaffold.yaml). You can use this on its own or alongside `projects`.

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

## Build locally on Kind

Stop or delete the first catalog before trying [the Dockerfile variant](../../examples/team-skaffold/local.yaml) in the same namespace. From `examples/team-skaffold`, keep the kubeconfig from the previous step and review the plan and [Dockerfile](../../examples/team-skaffold/site/Dockerfile).

```sh
bothy skaffold plan catalog-build --json
bothy skaffold run catalog-build --context kind-bothy-local --kubeconfig "$KUBECONFIG" --allow-build
kubectl --context kind-bothy-local -n team-catalog exec deployment/catalog -- cat /tmp/index.html
bothy skaffold delete catalog-build --context kind-bothy-local --kubeconfig "$KUBECONFIG"
bothy skaffold dev catalog-build --context kind-bothy-local --kubeconfig "$KUBECONFIG" --allow-build
```

Edit `site/index.html` and refresh [the catalog](http://127.0.0.1:18080). Skaffold rebuilds and loads the image into Kind. Press Ctrl-C to finish. Keep the Dockerfile unchanged between a one-off run and its deletion.

For your own pipeline, set [`build.local.push: false`](https://skaffold.dev/docs/builders/build-environments/local/) explicitly. Give each artifact a unique short image name, a dedicated context directory under the Skaffold file and a `docker` block. The Dockerfile path is relative to that context. Use the same image name with `imagePullPolicy: Never` in the manifest. The optional `inputDigest` tag policy tracks source changes.

Use a trusted [Kind context](https://skaffold.dev/docs/environment/local-cluster/) named `kind-<cluster>` with a matching cluster name, loopback API and local Docker socket. Remove Docker, BuildKit and Kind overrides. Bothy checks the context for symlinks, special files and `.git` before launch. Review the whole directory and any edits during `dev`. Dockerfile commands can run code and access the network. Skaffold can pull base images but never pushes these builds. Host hooks require separate consent.

## Supported inputs

- Use `skaffold/v4beta13` with named modules. [Dependencies](https://skaffold.dev/docs/design/config/#configuration-dependencies) must use `requires[].configs` in the same file. Choose one optional profile for port forwarding. Automatic profile activation is disabled.
- Use `manifests.rawYaml` with local files beneath the pipeline directory and `deploy.kubectl`. Resources must be named Deployments, Services or Jobs in the team namespace. Only loopback Service forwards are supported.
- Review every manifest edit and [host hook](https://skaffold.dev/docs/lifecycle-hooks/). Hooks execute on your machine and require `--allow-hooks`. Use namespace-scoped credentials. Agent mode, remote imports, custom builders, registry pushes, chart deployers, profile patches and Skaffold environment overrides are unsupported.
- Schedule a migration or consumer in one pipeline only. The [shop example](ci.md) tests a failed migration attempt, a duplicate order and a single worker.

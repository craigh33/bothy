# Develop the shop API in a monorepo

[All docs](../README.md)

Use [Bothy built from main](getting-started.md#install-with-go), Docker, Kind, kubectl, Skaffold and jq. The [example](../../examples/monorepo/bothy.yaml) starts locally without team credentials.

| Service | Source | What runs |
| --- | --- | --- |
| `api` | [Go code in a sibling directory](../../examples/linked/api) | Bothy builds the API from `../linked/api`, relative to `bothy.yaml`. |
| `worker` | [Skaffold build result](../../examples/monorepo/builds.json) | Bothy starts the pinned MongoDB client image. It reads the orders collection every five seconds. |
| `payments` | Team Deployment | The billing team runs Payments. You can inspect it with a separate read-only attachment. |

## Start locally

From the Bothy checkout, check the plan for the worker digest and the local MongoDB replica set.

```sh
cd examples/monorepo
bothy plan --runtime kind --json
bothy services --json
bothy up --runtime kind
bothy wait --timeout 90s --json
api=$(bothy ports --json | jq -er '.["api:8080"]')
curl -fsS -o /dev/null -w '%{http_code}\n' "http://$api/"
```

Expect HTTP 200. Readiness also checks that the worker can query orders. For a migration and an end-to-end order write, use the [PostgreSQL shop in CI](../guides/ci.md).

Open `bothy ui` or Bothy Desktop. Select the worker to see its configured image. Payments appears as read-only with owner `linked`. Only the API and worker have service switches.

Run `bothy dev --runtime kind api` and edit [main.go](../../examples/linked/api/main.go). The API rebuilds with the worker still pinned. Press Ctrl-C to stop watching. To retry after cancellation, run `bothy up --runtime kind` and repeat the wait and HTTP check. Finish with `bothy down`. Bothy retains the [local database](../reference/dev-config.md#local-mongodb) for the next launch.

## Inspect team Payments

This step is optional. Match `external.payments` to your team's context, namespace and Deployment. The example needs permission to get the `payments` Deployment in `billing`. Use a trusted kubeconfig.

```sh
bothy attach payments --context team-dev --kubeconfig "$HOME/.kube/team.yaml"
bothy status payments --json
bothy detach payments
```

[Detach](../reference/cli.md#inspect-a-linked-deployment) forgets the local attachment. The Deployment stays up. For the API to call Payments, configure [a reachable team endpoint](../reference/projects.md#team-endpoints). Copy `connections.billing` and `projects.api.connect` from the [linked example](../../examples/linked/bothy.yaml) into `bothy.local.yaml`, replace the sample URL and supply the `payments-client` Secret. After starting the API, run `bothy check api billing --json` to verify access from its pod.

## Read an existing MongoDB database

Stop the local workspace first. Merge [team.yaml](../../examples/monorepo/team.yaml) into `bothy.local.yaml`. For a clean checkout, run the following from `examples/monorepo`.

```sh
cp -n team.yaml bothy.local.yaml
bothy plan -e team --runtime kind --json
```

Check that `secretRefs` includes `orders-client/uri` and `addons` omits MongoDB. Ask your team to [supply that Secret](../reference/projects.md#existing-mongodb) in the reported workspace namespace. The URI must be reachable from the worker and allow reads on `orders`. Keep it out of the checkout.

```sh
bothy up -e team --runtime kind
bothy wait -e team --timeout 90s --json
bothy down -e team
```

The team database and Secret remain in place. Remove the settings you added from `bothy.local.yaml` to return to managed MongoDB. The override applies to every environment in this checkout.

# Local cloud services

[All docs](../README.md)

Run Google Cloud Storage, Pub/Sub and Azure Storage emulators in your workspace. Bothy starts the containers without a cloud account. For AWS services, see [MiniStack and Lambda](../reference/dev-config.md#local-aws-and-lambda).

To route local SNS messages to SQS, [import a topic and subscription](infrastructure.md#route-an-sns-topic-to-sqs). For Docker-only function workers, see [local queue triggers](queue-triggers.md).

## Try it

[Build Bothy from `main`](../tutorials/getting-started.md#install-with-go) and open [examples/cloud](../../examples/cloud/bothy.yaml) in the checkout. Its `bothy.yaml` connects a sample web container to all three emulators.

```yaml
name: cloud
projects:
  web:
    image: nginx:stable-alpine
    connect: [gcs, pubsub, azurite]
addons:
  gcs:
    resources:
      buckets: [bothy-cloud]
  pubsub:
    resources:
      topics: [orders]
      subscriptions: {worker: orders}
  azurite:
    resources:
      containers: [cloud]
      queues: [proof]
```

```sh
cd examples/cloud
bothy plan
bothy up
bothy status
bothy ports
```

Expect four ready deployments and five forwarded ports. To check storage, use the address beside `gcs:4443` in `bothy ports`. With the default port, this request returns a JSON bucket listing.

```sh
curl -fsS 'http://127.0.0.1:4443/storage/v1/b?project=bothy-local'
```

Run `bothy down` in the same directory when finished. Emulator data is disposable. Run `bothy up` again to recreate missing resources after a pod restarts.

## Declare local resources

Add `resources` to the built-in emulator under `addons`. Declarations run in every profile. Bothy creates missing resources before [setup jobs](../reference/projects.md#jobs) and applications start. `connect` supplies the client settings. Your application still chooses which resource names to use.

| Add-on | Fields | Example |
| --- | --- | --- |
| `gcs` | `buckets` | `[bothy-cloud]` |
| `pubsub` | `topics`, `subscriptions` | `{worker: orders}` creates a pull subscription called `worker` on the declared topic `orders`. |
| `azurite` | `containers`, `queues` | `containers: [cloud]` creates a Blob container. |

Use 3–63 lowercase letters, digits and single hyphens. Start with a letter and finish with a letter or digit. Avoid the reserved `goog` prefix for Google resources. Each list needs unique names.

Review names offline with `bothy plan --json` under `resources`. Provisioning uses temporary loopback forwards to the workspace emulators, including with `ports: []`. It never needs a cloud account or an externally supplied endpoint. Custom images cannot use these declarations.

A repeat launch preserves existing objects. Removing a declaration leaves its contents alone while the emulator runs. If a subscription already delivers to a push endpoint or reads from another topic, launch stops. Pick a fresh name or restore the original topic, then rerun `bothy up`.

## Connect your application

Add only the services your project needs to its `connect` list, or start a new project with `bothy init --connect gcs,pubsub,azurite`. For local builds, keep the same list and run `bothy dev`.

| Add-on | Address inside the workspace | Client settings injected by Bothy |
| --- | --- | --- |
| `gcs` | `http://gcs:4443` | `STORAGE_EMULATOR_HOST` for [fake-gcs-server](https://github.com/fsouza/fake-gcs-server) |
| `pubsub` | `pubsub:8085` | `PUBSUB_EMULATOR_HOST` and `PUBSUB_PROJECT_ID=bothy-local` for the [Pub/Sub emulator](https://cloud.google.com/pubsub/docs/emulator) |
| `azurite` | `azurite:10000` (Blob), `:10001` (Queue), `:10002` (Table) | `AZURE_STORAGE_CONNECTION_STRING` from the `bothy-azurite` Secret for [Azurite](https://learn.microsoft.com/azure/storage/common/storage-connect-azurite) |

Use SDKs that support the emulator settings. For Azure, pass the connection string to the client constructor. Bothy generates a separate `bothylocal` account key per workspace and retains it across `down`. Keep the connection string out of logs and source control.

For Helm or Kustomize, declare `addons: [gcs, pubsub, azurite]` at the top level and pass the settings through your chart or overlay. Reference the `AZURE_STORAGE_CONNECTION_STRING` key from the Secret above.

## Host access

Use the addresses from `bothy ports --json` for tools running on your computer. Keep the `http://` prefix for Storage and omit it for Pub/Sub. For Azurite, replace each service address in the workspace connection string with its own forwarded address and keep the `/bothylocal` path.

Use `ports: []` to keep a service inside the cluster. An explicit add-on starts in every profile.

```yaml
addons:
  gcs: {ports: []}
  pubsub: {ports: [{port: 8085, localPort: 18085}]}
  azurite: {ports: []}
```

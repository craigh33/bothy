# Local cloud services

Run Google Cloud Storage, Pub/Sub and Azure Storage emulators in your workspace. Bothy starts the containers without a cloud account. For AWS services, see [MiniStack and Lambda](dev-config.md#local-aws-and-lambda).

## Try it

[Build Bothy from `main`](getting-started.md#install-with-go) and open [examples/cloud](../examples/cloud/bothy.yaml) in the checkout. Its `bothy.yaml` connects a sample web container to all three emulators.

```yaml
name: cloud
projects:
  web:
    image: nginx:stable-alpine
    connect: [gcs, pubsub, azurite]
```

```sh
cd examples/cloud
bothy up
bothy status
bothy ports
```

Expect four ready deployments and five forwarded ports. To check storage, use the address beside `gcs:4443` in `bothy ports`. With the default port, this request returns a JSON bucket listing.

```sh
curl -fsS 'http://127.0.0.1:4443/storage/v1/b?project=bothy-local'
```

Run `bothy down` in the same directory when finished. Emulator data is disposable. Recreate buckets, topics and containers in your application or a [setup job](projects.md#jobs) when the pods restart.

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

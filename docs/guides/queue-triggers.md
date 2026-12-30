# Run a queue-triggered function

[All docs](../README.md)

Add a trigger to a [Compose function](functions.md). Bothy starts a local emulator alongside the handler and creates the source and a poison destination. Start a worker with `bothy listen`. Only a running worker consumes messages.

## Try all three providers

From a Bothy checkout with a local Docker engine, build the [example handlers](../../examples/function) and start the [queue configuration](../../examples/function/.bothy/queues.yaml).

```sh
cd examples/function
docker build -f Dockerfile.receipts -t bothy-example-receipts:local .
docker build -t bothy-example-lambda:local .
bothy plan -f .bothy/queues.yaml
bothy up -f .bothy/queues.yaml
bothy ports -f .bothy/queues.yaml
```

Send the same order to each provider. The publisher accepts a project-relative file containing one JSON object. Bothy builds the delivery envelope when a worker receives the message.

```sh
bothy publish echo events/order.json -f .bothy/queues.yaml
bothy listen echo --once -f .bothy/queues.yaml
bothy publish events events/order.json -f .bothy/queues.yaml
bothy listen events --once -f .bothy/queues.yaml
bothy publish receipts events/order.json -f .bothy/queues.yaml
bothy listen receipts --once -f .bothy/queues.yaml
```

Expect `delivered` for each message. `--once` polls once and can return `idle` before a message is available. Poll again or omit `--once` to keep listening until Ctrl+C. Each queue or subscription allows one Bothy listener. Add `--json` for one result per line.

In the TUI or Desktop, open the queue configuration and choose **Publish message** or **Process one message**. Both actions ask for confirmation.

## Try a retry and a bad message

```sh
bothy publish receipts events/retry.json -f .bothy/queues.yaml
bothy listen receipts --once --json -f .bothy/queues.yaml
bothy publish events events/missing.json -f .bothy/queues.yaml
bothy listen events --once --json -f .bothy/queues.yaml
bothy down -f .bothy/queues.yaml
```

On a fresh volume the first handler saves the receipt and returns HTTP 503. The next attempt finds the receipt and succeeds. The second order lacks an ID. After three failed attempts, expect `quarantined` with destination `shipping-poison`.

`bothy down` removes the local emulators, including pending and quarantined messages. The example’s named receipts volume survives. Stop foreground listeners with Ctrl+C before shutdown.

## Configure your project

Use `.bothy/bothy.yaml` for the normal workflow without `-f`. Choose the triggers you need. Each key under `functions` must match a service in `compose.yaml` with a [dynamic loopback port](functions.md#use-your-own-handler).

```yaml
compose:
  files: [compose.yaml]
  functions:
    billing:
      protocol: lambda
      port: 8080
      trigger: {provider: sqs, queue: invoices}
    shipping:
      protocol: cloudevent
      port: 8080
      path: /events
      trigger: {provider: pubsub, topic: orders, subscription: dispatch}
    archive:
      protocol: http
      port: 8080
      path: /orders
      trigger: {provider: azurite, queue: orders}
```

| Trigger | Handler input | Acknowledgement |
| --- | --- | --- |
| AWS SQS via MiniStack | One record in a [Lambda SQS event](https://docs.aws.amazon.com/lambda/latest/dg/with-sqs.html). The body is a string. | Delete with the receipt handle on success. A non-empty [`batchItemFailures`](https://docs.aws.amazon.com/lambda/latest/dg/services-sqs-errorhandling.html) retries the record. |
| Google Cloud Pub/Sub | A structured [CloudEvent](https://cloud.google.com/eventarc/docs/cloudevents-json) with the base64 payload in `data.message.data`. | Acknowledge the pull subscription’s delivery after success. Different subscriptions on a topic receive separate copies. |
| Azure Queue Storage via Azurite | The plain JSON message body sent over HTTP. | Delete with the message ID and pop receipt after success. Use UTF-8 JSON within the 64 KiB encoded message limit. |

Names use 3–56 lowercase letters, digits or single hyphens. Start with a letter and end with a letter or digit. Reserve `-poison` for failures and avoid the `goog` prefix on Google resources. Bothy adds `bothy-sqs`, `bothy-pubsub` or `bothy-azurite` only for enabled handlers. Review them with `bothy plan` before launching.

### Delivery guarantees

- Each worker leases one message for 180 seconds and tries the handler up to three times, one second apart. Keep handlers idempotent. A timeout or a lost acknowledgement can cause redelivery.
- After repeated failure, Bothy copies the original body to `<queue>-poison` before deleting the source message. Pub/Sub uses a topic and pull subscription both named `<subscription>-poison`. An interrupted worker or a failed copy leaves the original for redelivery.
- Bothy uses only the current workspace’s local Docker bindings. The emulators require no cloud account. This workflow covers handler delivery and retries. It does not run Azure Functions Core Tools or model cloud IAM, scaling or provider retry schedules.
- Use `bothy invoke` for direct [fixture replay](functions.md) without queueing or automatic retries.

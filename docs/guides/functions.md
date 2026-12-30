# Replay a function locally

[All docs](../README.md)

Send one JSON file to a running [Compose service](compose.md). Bothy checks the Docker context, container identity and current loopback port before sending the request. You don’t need a cluster, a cloud account or a queue.

To exercise delivery, retries and acknowledgement, [attach a local queue trigger](queue-triggers.md).

## Try the example

From a Bothy checkout, build the [Go order handler](../../examples/function/cmd/receipts) on your local Docker engine.

```sh
cd examples/function
docker build -f Dockerfile.receipts -t bothy-example-receipts:local .
bothy plan
bothy up
bothy wait --timeout 45s
bothy invoke receipts events/order.json --json
bothy invoke events events/cloud.json --json
bothy invoke receipts events/missing.json --json
```

The first call saves a receipt for `order-41` in the workspace volume. The filename is a hash of the order ID. The CloudEvent contains the same order. Both handlers share the volume, so the second call returns `"duplicate":true` and the receipt count stays at one. The last event lacks an order ID. The handler returns HTTP 202 with the path of the quarantined event.

In the TUI or Desktop, choose **Invoke function**, select **receipts**, enter `events/order.json` and confirm. Stop the workspace with `bothy down` when you're done, or leave it running for the crash test.

## Replay after a crash

Run `bothy invoke receipts events/crash.json`. On its first delivery the handler saves order 42 and exits before it can reply. Expect a “no function response” error. A failed request can still have side effects. Bothy sends no automatic retries.

```sh
bothy down
bothy up
bothy wait --timeout 45s
bothy invoke receipts events/crash.json --json
bothy down
```

The handler recognises the saved order and returns `"duplicate":true`. Deduplication and quarantine are part of this example’s code. Named volumes survive `bothy down`. For a fresh run, add `-e another` to each Bothy command, including shutdown.

## Try the Lambda emulator

From the same directory with the previous workspace stopped, build the [Lambda image](../../examples/function/Dockerfile) and enable its profile.

```sh
docker build -t bothy-example-lambda:local .
bothy up --profile lambda
bothy ports
bothy invoke echo events/order.json --json
bothy down
```

Once the emulator is listening, the response contains a request ID. The example runs the handler locally. It doesn't register a cloud function or subscribe to events.

## Use your own handler

Add a dynamic loopback binding to your service in `compose.yaml`. The handler should listen on the container interface.

```yaml
services:
  receipts:
    image: bothy-example-receipts:local
    ports:
      - {target: 8080, host_ip: 127.0.0.1}
```

In `.bothy/bothy.yaml`, use the same service name and container port. Restart the workspace after changing these settings.

```yaml
name: orders
compose:
  files: [compose.yaml]
  functions:
    receipts: {protocol: http, port: 8080, path: /orders}
```

| Protocol | POST request |
| --- | --- |
| `http` | JSON object to `path`, default `/` |
| `cloudevent` | Structured `application/cloudevents+json` with `specversion: "1.0"`, `id`, `source` and `type` to `path`, default `/` |
| `lambda` | JSON object to the Lambda emulator's fixed invocation path. Omit `path`. |

Use a project-relative file containing one JSON object up to 1 MiB. The handler has 30 seconds to return a successful status and either JSON up to 1 MiB or an empty body. Bothy doesn't follow redirects. Add `--json` to include the HTTP `status` and `response` in the output.

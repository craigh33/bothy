# Use infrastructure outputs locally

[All docs](../README.md)

Have your deployment pipeline publish one small, non-secret `bothy` output. Developers can then run the project without installing Terraform, OpenTofu or Pulumi, logging into a cloud account or accessing a state backend. Bothy reads a local file. It never runs infrastructure code, fetches an artifact or copies database rows.

## Try the example

From a Bothy checkout, use the [sample project](../../examples/infrastructure/.bothy/bothy.yaml) and [synthetic export](../../examples/infrastructure/environment.yaml).

```sh
cd examples/infrastructure
bothy infra import environment.yaml
```

Review the resource names, owners and consumers. Repeat the command with the printed `--apply` ID, then check what would start.

```sh
bothy infra import environment.yaml --apply REVIEW_ID
bothy plan --json
```

The API uses a local PostgreSQL database, local S3 and SQS emulation and a team Payments URL. The example uses Nginx and a sleeping worker to illustrate wiring. The [shop example](../../examples/shop) runs a migration and processes synthetic orders. Start separately with `bothy up` or `bothy dev` when ready. Stop with `bothy down`.

## Set up your pipeline

Define a **single object output** named `bothy`. Build it from an allowlist of values inside trusted CI. After a successful deploy, run the command for your tool and publish only the resulting file through your team's usual artifact channel.

| Tool | Command | `source.tool` |
| --- | --- | --- |
| [Terraform](https://developer.hashicorp.com/terraform/cli/commands/output) | `terraform output -json bothy > environment.json` | `terraform` |
| [OpenTofu](https://opentofu.org/docs/cli/commands/output/) | `tofu output -json bothy > environment.json` | `opentofu` |
| [Pulumi](https://www.pulumi.com/docs/iac/cli/commands/pulumi_stack_output/) | `pulumi stack output bothy --stack org/shop/dev --json > environment.json` | `pulumi` |

Terraform and OpenTofu can print sensitive outputs in JSON. Never export whole state, plans, secrets, credentials or environment dumps. Leave Pulumi secret display disabled. Use trusted delivery and verify the artifact's origin before importing it. Source labels identify a build but cannot authenticate its publisher.

Bothy accepts a single JSON or YAML document up to 1 MiB. The output must have this shape. Use a unique revision per export and a short, future RFC 3339 expiry.

```yaml
apiVersion: bothy.dev/v1alpha1
kind: Environment
project: shop
environment: team-dev
source:
  tool: terraform
  stack: shop-dev
  revision: build-482
  expiresAt: '2030-01-01T00:00:00Z'
resources:
  orders: {type: postgres.database, secretRef: orders-client/uri}
  receipts: {type: aws.s3.bucket, name: shop-dev-receipts}
  jobs: {type: aws.sqs.queue, name: shop-dev-orders}
  worker: {type: aws.lambda.function, artifactRef: order-worker}
  payments: {type: https, url: https://payments.dev.example.com}
```

For Pulumi, set `tool: pulumi` and `stack: org/shop/dev` in **both** files. For OpenTofu, use `tool: opentofu`. Match `project` to the Bothy workspace `name`. Use a lowercase service name for each resource key.

## Configure the checkout

Commit the following settings in `.bothy/bothy.yaml` alongside your real projects. Pin `revision` to require an exact build, or leave it out to review successive revisions. The source environment identifies the team deployment. All local `-e` environments of this configuration share the reviewed input.

```yaml
name: shop
infrastructure:
  tool: terraform
  stack: shop-dev
  environment: team-dev
  resources:
    orders: {mode: local, name: shop}
    receipts: {mode: local}
    jobs: {mode: local}
    worker: {mode: project, project: worker}
    payments: {mode: linked, variable: PAYMENTS_URL}
projects:
  api:
    context: ./api
    connect: [postgres, ministack, payments]
    env: {PGDATABASE: shop}
  worker:
    context: ./worker
    connect: [ministack]
```

| Export | Local decision |
| --- | --- |
| `postgres.database` | `local` creates a database named after the resource key or `name`. Connect to `postgres`. For existing data, use `linked` with `variable: DATABASE_URL` and connect to `orders`. Supply `secretRef: secret-name/key` for a Kubernetes Secret already present in the workspace namespace. |
| `aws.s3.bucket` or `aws.sqs.queue` | `local` creates the exported `name` in MiniStack. A checkout can override the queue name with `name`. |
| `aws.sns.topic` | `local` uses the resource key or the checkout’s `name` as the topic. The source name is descriptive. |
| `aws.sns.subscription` | `local` routes one `topic` key to one `queue` key. Both must be local SNS and SQS resources in this export. |
| `gcp.storage.bucket` | `local` creates a bucket in `gcs`. |
| `gcp.pubsub.topic`, `gcp.pubsub.subscription` | `local` creates a topic and pull subscription in `pubsub`. The subscription's `topic` must reference a locally mapped topic key. |
| `azure.storage.container`, `azure.storage.queue` | `local` creates a Blob container or Storage queue in `azurite`. |
| `aws.lambda.function` | `project` selects a declared worker. Configure its build, image and triggers in the project. The artifact reference is descriptive. |
| `https` | `linked` supplies the URL to the named variable only for projects that connect to the resource key. Use a credential-free HTTPS URL without a query or fragment. Use `project` to select a local fixture and configure the client address yourself. |
| Unused resource | `{mode: omit}` skips it. An unsupported type must contain only `type`. Unknown fields, missing required resources and unmapped exports block import. |

## Route an SNS topic to SQS

The [OpenTofu export](../../examples/infrastructure/notifications/environment.yaml) describes the connection using logical keys. The [checkout](../../examples/infrastructure/notifications/.bothy/bothy.yaml) names the local topic `orders` and queue `receipts`. A project with `connect: [ministack]` gets the emulator endpoint. Configure the application to use those local names.

```yaml
resources:
  events: {type: aws.sns.topic, name: shared-events}
  jobs: {type: aws.sqs.queue, name: shared-jobs}
  delivery: {type: aws.sns.subscription, topic: events, queue: jobs}
```

Install the AWS CLI for provisioning. From a Bothy checkout, review the changes and replace `REVIEW_ID` with the returned `reviewID` before applying.

```sh
cd examples/infrastructure/notifications
bothy infra import environment.yaml --json
bothy infra import environment.yaml --apply REVIEW_ID
bothy plan
bothy up
bothy ports
```

Publish to `orders` through the local `ministack:4566` endpoint. The `receipts` queue receives the SNS notification envelope. Use `bothy down` when finished.

Imports create local subscriptions without filters. They never import messages, policies or remote endpoints. Duplicate topic–queue pairs are rejected. Removing a mapping leaves the previous subscription in retained MiniStack data. Use a fresh environment to test a different route in isolation.

## Import Google and Azure resources

Try the [sample export](../../examples/infrastructure/cloud/environment.yaml) with its [project settings](../../examples/infrastructure/cloud/.bothy/bothy.yaml).

```sh
cd examples/infrastructure/cloud
bothy infra import environment.yaml --json
# After reviewing the changes, replace REVIEW_ID with the returned reviewID.
bothy infra import environment.yaml --apply REVIEW_ID
bothy plan
```

Google and Azure resources use the logical key as the [emulator name](cloud-services.md#declare-local-resources). Override it with `name` in the checkout mapping. The optional export `name` stays in the private import and never selects a destination.

In this example, the `worker` subscription refers to the export key `events`. The checkout maps that topic to `orders`, so `worker` pulls from `orders`. Run `bothy up` to create the local resources. Contents, access policies and existing subscriptions remain with their owners.

## Update or recover

- In the CLI, use `bothy infra import environment.json --json` to preview. Check `changes` and `reviewID`. Repeating the same import makes no edits. A renamed queue changes one row. Consumers include all projects and jobs connected to its local emulator. Resource values stay out of the review.
- In the TUI or Desktop, open the configured project and choose **Import infrastructure**. Select the export path and confirm the review. Restart an active session explicitly after checking the launch plan.
- Bothy writes the current and previous bindings together in `.bothy/bothy.infra.local.json`. A flat `bothy.yaml` uses `.bothy/bothy.root.infra.local.json`. Keep `*.local.json` and downloaded exports out of Git and build contexts. The generated file includes endpoint addresses and reference names. Leave personal changes in [the local override](../reference/projects.md#files-and-overrides).
- To return to the previous import, preview `bothy infra undo` and repeat with `--apply REVIEW_ID` or choose **Undo infrastructure import**. The previous export must still match the project and be unexpired. This restores settings only. It leaves existing data and running services alone.
- If a review is stale, preview again. If the source expired, obtain a new export and update any pinned revision. After an accidental edit to the generated file, move it aside and import a trusted copy. Removing `infrastructure` from the project disables the bindings.

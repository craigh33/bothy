"""Provision a development stack through the port-forwarded MiniStack API."""
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import zipfile


class LocalAWS:
    def __init__(self, endpoint):
        self.endpoint = endpoint
        self.region = os.environ.get("AWS_REGION", "eu-west-1")

    def __call__(self, service, method, *args, missing=()):
        result = subprocess.run(["aws", "--endpoint-url", self.endpoint, "--region", self.region,
                                 "--output", "json", service, method, *args], capture_output=True, text=True)
        if result.returncode:
            if any(f"({code})" in result.stderr for code in missing):
                return None
            raise RuntimeError(f"{service} {method}: {result.stderr.strip()}")
        return json.loads(result.stdout) if result.stdout.strip() else {}

    def arn(self, service, name):
        return f"arn:aws:{service}:{self.region}:000000000000:{name}"


def resources(aws, cfg, functions):
    buckets = set(cfg.get("buckets", []))
    buckets.update(f.get("bucket", "bothy-lambda-artifacts") for f in functions.values() if "artifact" in f)
    for bucket in sorted(buckets):
        if aws("s3api", "head-bucket", "--bucket", bucket, missing=("404", "NoSuchBucket", "NotFound")) is None:
            options = [] if aws.region == "us-east-1" else ["--create-bucket-configuration", f"LocationConstraint={aws.region}"]
            aws("s3api", "create-bucket", "--bucket", bucket, *options)
    for topic in cfg.get("topics", []):
        aws("sns", "create-topic", "--name", topic)
    for queue in cfg.get("queues", []):
        aws("sqs", "create-queue", "--queue-name", queue, "--attributes", "VisibilityTimeout=360")
    subscriptions = cfg.get("subscriptions", [])
    for queue in {s["queue"] for s in subscriptions}:
        queue_arn = aws.arn("sqs", queue)
        url = aws("sqs", "get-queue-url", "--queue-name", queue)["QueueUrl"]
        topics = [aws.arn("sns", s["topic"]) for s in subscriptions if s["queue"] == queue]
        policy = {"Version": "2012-10-17", "Statement": [{"Effect": "Allow", "Principal": {"Service": "sns.amazonaws.com"},
                  "Action": "sqs:SendMessage", "Resource": queue_arn, "Condition": {"ArnEquals": {"aws:SourceArn": topics}}}]}
        aws("sqs", "set-queue-attributes", "--queue-url", url, "--attributes", json.dumps({"Policy": json.dumps(policy)}))
    for sub in subscriptions:
        topic, queue = aws.arn("sns", sub["topic"]), aws.arn("sqs", sub["queue"])
        arn = aws("sns", "subscribe", "--topic-arn", topic, "--protocol", "sqs", "--notification-endpoint", queue,
                  "--return-subscription-arn")["SubscriptionArn"]
        aws("sns", "set-subscription-attributes", "--subscription-arn", arn, "--attribute-name", "FilterPolicy",
            "--attribute-value", json.dumps(sub.get("filter", {})))
    for name, path in cfg.get("secrets", {}).items():
        if aws("secretsmanager", "describe-secret", "--secret-id", name, missing=("ResourceNotFoundException",)) is None:
            aws("secretsmanager", "create-secret", "--name", name, "--secret-string", "file://" + path)
        else:
            aws("secretsmanager", "put-secret-value", "--secret-id", name, "--secret-string", "file://" + path)


def gateway(aws, name, route):
    api = route["id"]
    if aws("apigateway", "get-rest-api", "--rest-api-id", api, missing=("NotFoundException",)) is None:
        aws("apigateway", "create-rest-api", "--name", api, "--tags", f"ms-custom-id={api}",
            "--binary-media-types", "multipart/form-data")
    args = ["--rest-api-id", api]
    paths = {r["path"]: r["id"] for r in aws("apigateway", "get-resources", *args)["items"]}
    path, resource = "", paths["/"]
    for part in route["path"].strip("/").split("/"):
        if not part: continue
        path += "/" + part
        resource = paths.get(path) or aws("apigateway", "create-resource", *args, "--parent-id", resource,
                                          "--path-part", part)["id"]
    method = [*args, "--resource-id", resource, "--http-method", route.get("method", "POST")]
    aws("apigateway", "put-method", *method, "--authorization-type", "NONE")
    arn = aws.arn("lambda", f"function:bothy-{name}")
    aws("apigateway", "put-integration", *method, "--type", "AWS_PROXY", "--integration-http-method", "POST",
        "--uri", f"arn:aws:apigateway:{aws.region}:lambda:path/2015-03-31/functions/{arn}/invocations")
    aws("apigateway", "create-deployment", *args, "--stage-name", "local")


def functions(aws, config, previous):
    buckets = {}
    with tempfile.TemporaryDirectory() as tmp:
        archive = Path(tmp) / "proxy.zip"
        with zipfile.ZipFile(archive, "w") as package:
            package.writestr("bootstrap", "#!/bin/sh\nexit 0\n")
        for name in sorted(previous.keys() | config.keys()):
            function = "bothy-" + name
            f = config.get(name)
            if f is not None:
                url = f"http://{name}:{f.get('port', 8080)}/2015-03-31/functions/function/invocations"
                environment = json.dumps({"Variables": {"MINISTACK_LAMBDA_PROXY_URL": url}})
                args = ["--function-name", function, "--environment", environment, "--timeout", str(f.get("timeout", 60))]
                if aws("lambda", "get-function", "--function-name", function, missing=("ResourceNotFoundException",)) is None:
                    aws("lambda", "create-function", *args, "--runtime", "provided.al2023", "--handler", "bootstrap",
                        "--architectures", f.get("architecture", "arm64"), "--zip-file", f"fileb://{archive}",
                        "--role", "arn:aws:iam::000000000000:role/bothy-lambda")
                else:
                    aws("lambda", "update-function-configuration", *args)
                aws("lambda", "wait", "function-active-v2", "--function-name", function)
                for route in f.get("routes", []): gateway(aws, name, route)
            for trigger in previous.get(name, {}).get("buckets", []):
                buckets.setdefault(trigger["name"], [])
            for trigger in (f or {}).get("buckets", []):
                events = buckets.setdefault(trigger["name"], [])
                entry = {"Id": f"bothy-{name}-{len(events)}", "LambdaFunctionArn": aws.arn("lambda", f"function:{function}"),
                         "Events": ["s3:ObjectCreated:*"]}
                if "prefix" in trigger:
                    entry["Filter"] = {"Key": {"FilterRules": [{"Name": "prefix", "Value": trigger["prefix"]}]}}
                events.append(entry)
            queues = {q["name"]: q for q in (f or {}).get("queues", [])}
            for queue in queues.keys() | {q["name"] for q in previous.get(name, {}).get("queues", [])}:
                source = ["--function-name", function, "--event-source-arn", aws.arn("sqs", queue)]
                mappings = aws("lambda", "list-event-source-mappings", *source)["EventSourceMappings"]
                if queue not in queues:
                    for mapping in mappings: aws("lambda", "delete-event-source-mapping", "--uuid", mapping["UUID"])
                    continue
                q = queues[queue]
                options = ["--batch-size", str(q.get("batchSize", 1))]
                if q.get("reportFailures"): options += ["--function-response-types", "ReportBatchItemFailures"]
                if mappings: aws("lambda", "update-event-source-mapping", "--uuid", mappings[0]["UUID"], *options)
                else: aws("lambda", "create-event-source-mapping", *source, *options)
            if f is None:
                aws("lambda", "delete-function", "--function-name", function, missing=("ResourceNotFoundException",))
    for bucket, events in buckets.items():
        existing = aws("s3api", "get-bucket-notification-configuration", "--bucket", bucket)
        existing["LambdaFunctionConfigurations"] = [
            e for e in existing.get("LambdaFunctionConfigurations", []) if not e.get("Id", "").startswith("bothy-")] + events
        aws("s3api", "put-bucket-notification-configuration", "--bucket", bucket,
            "--notification-configuration", json.dumps(existing))
    old_apis = {r["id"] for f in previous.values() for r in f.get("routes", [])}
    new_apis = {r["id"] for f in config.values() for r in f.get("routes", [])}
    for api in old_apis - new_apis:
        aws("apigateway", "delete-rest-api", "--rest-api-id", api, missing=("NotFoundException",))


if __name__ == "__main__":
    mode, endpoint, selection = sys.argv[1:]
    aws = LocalAWS(endpoint)
    config = json.loads(Path(selection).read_text())
    if mode == "resources":
        resources(aws, config["aws"], config["functions"])
    elif mode == "functions":
        state = Path(".bothy") / f"{os.environ['BOTHY_CLUSTER']}-{os.environ['SELECTED_CLUSTER_NAME']}-{os.environ['K8S_NAMESPACE']}-functions.json"
        previous = json.loads(state.read_text()) if state.exists() else {}
        functions(aws, config["functions"], previous)
        with tempfile.NamedTemporaryFile(mode="w", dir=state.parent, delete=False) as file:
            json.dump(config["functions"], file)
        os.replace(file.name, state)

package stack

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

type AWSConfig struct {
	Buckets, Topics, Queues []string
	Subscriptions           []struct {
		Topic, Queue string
		Filter       object
	}
	Secrets map[string]string
}

func (c AWSConfig) configured() bool {
	return len(c.Buckets)+len(c.Topics)+len(c.Queues)+len(c.Subscriptions)+len(c.Secrets) > 0
}

type trigger struct {
	Name, Prefix   string
	BatchSize      int  `yaml:"batchSize"`
	ReportFailures bool `yaml:"reportFailures"`
}
type Function struct {
	Artifact             *Artifact
	Bucket, Architecture string
	Timeout, Port        int
	Buckets, Queues      []trigger
	Routes               []struct{ ID, Path, Method string }
}

func (f Function) bucket() string {
	if f.Bucket != "" {
		return f.Bucket
	}
	return "bothy-lambda-artifacts"
}

func (s *Stack) functionState() string {
	return filepath.Join(s.Dir, s.Backend+"-"+s.Cluster+"-"+s.Namespace+"-functions.json")
}

const region = "eu-west-1"

type emulator string

func arn(service, name string) string {
	return "arn:aws:" + service + ":" + region + ":000000000000:" + name
}

func (api emulator) call(result any, args ...string) error {
	cmd := exec.Command("aws", append([]string{"--endpoint-url", string(api), "--region", region, "--output", "json"}, args...)...)
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(entry, "AWS_") {
			cmd.Env = append(cmd.Env, entry)
		}
	}
	cmd.Env = append(cmd.Env, "AWS_REGION="+region, "AWS_ACCESS_KEY_ID=test", "AWS_SECRET_ACCESS_KEY=test", "AWS_PAGER=", "AWS_CONFIG_FILE="+os.DevNull, "AWS_SHARED_CREDENTIALS_FILE="+os.DevNull, "AWS_EC2_METADATA_DISABLED=true", "NO_PROXY=127.0.0.1", "no_proxy=127.0.0.1")
	b, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			msg := strings.TrimSpace(string(exit.Stderr))
			for _, code := range []string{"404", "NoSuchBucket", "NotFound", "NotFoundException", "ResourceNotFoundException"} {
				if strings.Contains(msg, "("+code+")") {
					return fmt.Errorf("%s %s: %w", args[0], args[1], os.ErrNotExist)
				}
			}
			return fmt.Errorf("%s %s: %s", args[0], args[1], msg)
		}
		return err
	}
	if result == nil {
		return nil
	}
	// AWS CLI prints nothing for a bucket without notification rules.
	if args[0] == "s3api" && args[1] == "get-bucket-notification-configuration" && len(strings.TrimSpace(string(b))) == 0 {
		return nil
	}
	if err := json.Unmarshal(b, result); err != nil {
		return fmt.Errorf("%s %s: %w", args[0], args[1], err)
	}
	return nil
}

func (s *Stack) ministack(action string) error {
	if err := Run(s.Kube("rollout", "status", "deployment/ministack", "--timeout=300s")); err != nil {
		return err
	}
	endpoint, stop, err := s.tunnel("ministack", "4566")
	if err != nil {
		return err
	}
	defer stop()
	api := emulator(endpoint)
	if action == "aws-services" {
		return api.resources(s.Plan)
	}
	dir, err := os.MkdirTemp("", "bothy-lambda-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if action == "stage" {
		for name, f := range s.Plan.Functions {
			if f.Artifact == nil {
				continue
			}
			file, err := f.Artifact.download(filepath.Join(dir, name+".zip"))
			if err != nil {
				return err
			}
			version, err := versionFor(file, f.Architecture)
			if err != nil {
				return err
			}
			if err = api.call(nil, "s3", "cp", file, "s3://"+f.bucket()+"/"+name+"/"+version+".zip", "--only-show-errors"); err != nil {
				return err
			}
			if err = resolveOverlay(filepath.Join(s.Out, "apps", name), "", version); err != nil {
				return err
			}
		}
		return nil
	}
	previous := map[string]Function{}
	if b, e := os.ReadFile(s.functionState()); e == nil {
		if err = json.Unmarshal(b, &previous); err != nil {
			return err
		}
	} else if !errors.Is(e, os.ErrNotExist) {
		return e
	}
	archive := filepath.Join(dir, "proxy.zip")
	file, err := os.Create(archive)
	if err != nil {
		return err
	}
	z := zip.NewWriter(file)
	entry, err := z.Create("bootstrap")
	if err == nil {
		_, err = entry.Write([]byte("MiniStack proxy"))
	}
	if err = errors.Join(err, z.Close(), file.Close()); err != nil {
		return err
	}
	if err = api.functions(s.Plan.Functions, previous, archive); err != nil {
		return err
	}
	return Save(s.functionState(), s.Plan.Functions)
}

func (api emulator) resources(plan Plan) error {
	c := plan.AWS
	buckets := map[string]bool{}
	for _, name := range c.Buckets {
		buckets[name] = true
	}
	for _, f := range plan.Functions {
		if f.Artifact != nil {
			buckets[f.bucket()] = true
		}
	}
	for name := range buckets {
		err := api.call(nil, "s3api", "head-bucket", "--bucket", name)
		if errors.Is(err, os.ErrNotExist) {
			err = api.call(nil, "s3api", "create-bucket", "--bucket", name, "--create-bucket-configuration", "LocationConstraint="+region)
		}
		if err != nil {
			return err
		}
	}
	for _, topic := range c.Topics {
		if err := api.call(nil, "sns", "create-topic", "--name", topic); err != nil {
			return err
		}
	}
	for _, q := range c.Queues {
		if err := api.call(nil, "sqs", "create-queue", "--queue-name", q, "--attributes", "VisibilityTimeout=360"); err != nil {
			return err
		}
	}
	policies := map[string][]string{}
	for _, sub := range c.Subscriptions {
		policies[sub.Queue] = append(policies[sub.Queue], arn("sns", sub.Topic))
	}
	for q, topics := range policies {
		var out struct{ QueueURL string }
		if err := api.call(&out, "sqs", "get-queue-url", "--queue-name", q); err != nil {
			return err
		}
		policy, err := json.Marshal(object{"Version": "2012-10-17", "Statement": []object{{"Effect": "Allow", "Principal": object{"Service": "sns.amazonaws.com"}, "Action": "sqs:SendMessage", "Resource": arn("sqs", q), "Condition": object{"ArnEquals": object{"aws:SourceArn": topics}}}}})
		if err != nil {
			return err
		}
		attrs, err := json.Marshal(object{"Policy": string(policy)})
		if err != nil {
			return err
		}
		if err = api.call(nil, "sqs", "set-queue-attributes", "--queue-url", out.QueueURL, "--attributes", string(attrs)); err != nil {
			return err
		}
	}
	for _, sub := range c.Subscriptions {
		var out struct{ SubscriptionArn string }
		if err := api.call(&out, "sns", "subscribe", "--topic-arn", arn("sns", sub.Topic), "--protocol", "sqs", "--notification-endpoint", arn("sqs", sub.Queue), "--return-subscription-arn"); err != nil {
			return err
		}
		if sub.Filter == nil {
			sub.Filter = object{}
		}
		filter, err := json.Marshal(sub.Filter)
		if err != nil {
			return err
		}
		if err = api.call(nil, "sns", "set-subscription-attributes", "--subscription-arn", out.SubscriptionArn, "--attribute-name", "FilterPolicy", "--attribute-value", string(filter)); err != nil {
			return err
		}
	}
	for name, path := range c.Secrets {
		op, flag := "put-secret-value", "--secret-id"
		if err := api.call(nil, "secretsmanager", "describe-secret", "--secret-id", name); errors.Is(err, os.ErrNotExist) {
			op, flag = "create-secret", "--name"
		} else if err != nil {
			return err
		}
		if err := api.call(nil, "secretsmanager", op, flag, name, "--secret-string", "file://"+path); err != nil {
			return err
		}
	}
	return nil
}

func (api emulator) gateway(function, id, path, method string) error {
	if err := api.call(nil, "apigateway", "get-rest-api", "--rest-api-id", id); errors.Is(err, os.ErrNotExist) {
		if err = api.call(nil, "apigateway", "create-rest-api", "--name", id, "--tags", "ms-custom-id="+id, "--binary-media-types", "multipart/form-data"); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	var result struct{ Items []struct{ Path, ID string } }
	if err := api.call(&result, "apigateway", "get-resources", "--rest-api-id", id); err != nil {
		return err
	}
	ids := map[string]string{}
	for _, v := range result.Items {
		ids[v.Path] = v.ID
	}
	current, parent := "", ids["/"]
	for _, part := range strings.Split(path, "/") {
		if part == "" {
			continue
		}
		current += "/" + part
		if ids[current] == "" {
			var r struct{ ID string }
			if err := api.call(&r, "apigateway", "create-resource", "--rest-api-id", id, "--parent-id", parent, "--path-part", part); err != nil {
				return err
			}
			ids[current] = r.ID
		}
		parent = ids[current]
	}
	if method == "" {
		method = "POST"
	}
	if err := api.call(nil, "apigateway", "put-method", "--rest-api-id", id, "--resource-id", parent, "--http-method", method, "--authorization-type", "NONE"); err != nil {
		return err
	}
	uri := "arn:aws:apigateway:" + region + ":lambda:path/2015-03-31/functions/" + arn("lambda", "function:"+function) + "/invocations"
	if err := api.call(nil, "apigateway", "put-integration", "--rest-api-id", id, "--resource-id", parent, "--http-method", method, "--type", "AWS_PROXY", "--integration-http-method", "POST", "--uri", uri); err != nil {
		return err
	}
	return api.call(nil, "apigateway", "create-deployment", "--rest-api-id", id, "--stage-name", "local")
}

func (api emulator) functions(current, previous map[string]Function, archive string) error {
	buckets := map[string][]object{}
	obsolete := map[string]bool{}
	names := map[string]bool{}
	for n, f := range previous {
		names[n] = true
		for _, r := range f.Routes {
			obsolete[r.ID] = true
		}
		for _, b := range f.Buckets {
			buckets[b.Name] = []object{}
		}
	}
	for n := range current {
		names[n] = true
	}
	for _, n := range slices.Sorted(maps.Keys(names)) {
		function := "bothy-" + n
		f, active := current[n]
		if active {
			if f.Port == 0 {
				f.Port = 8080
			}
			if f.Timeout == 0 {
				f.Timeout = 60
			}
			if f.Architecture == "" {
				f.Architecture = "arm64"
			}
			endpoint := fmt.Sprintf("http://%s:%d/2015-03-31/functions/function/invocations", n, f.Port)
			env, err := json.Marshal(object{"Variables": object{"MINISTACK_LAMBDA_PROXY_URL": endpoint}})
			if err != nil {
				return err
			}
			args := []string{"lambda", "update-function-configuration", "--function-name", function, "--environment", string(env), "--timeout", strconv.Itoa(f.Timeout)}
			if err = api.call(nil, "lambda", "get-function", "--function-name", function); errors.Is(err, os.ErrNotExist) {
				args[1] = "create-function"
				args = append(args, "--runtime", "provided.al2023", "--handler", "bootstrap", "--architectures", f.Architecture, "--zip-file", "fileb://"+archive, "--role", "arn:aws:iam::000000000000:role/bothy-lambda")
			} else if err != nil {
				return err
			}
			if err = api.call(nil, args...); err != nil {
				return err
			}
			if err = api.call(nil, "lambda", "wait", "function-active-v2", "--function-name", function); err != nil {
				return err
			}
			for _, r := range f.Routes {
				delete(obsolete, r.ID)
				if err = api.gateway(function, r.ID, r.Path, r.Method); err != nil {
					return err
				}
			}
		}
		for _, b := range f.Buckets {
			entry := object{"Id": fmt.Sprintf("%s-%d", function, len(buckets[b.Name])), "LambdaFunctionArn": arn("lambda", "function:"+function), "Events": []string{"s3:ObjectCreated:*"}}
			if b.Prefix != "" {
				entry["Filter"] = object{"Key": object{"FilterRules": []object{{"Name": "prefix", "Value": b.Prefix}}}}
			}
			buckets[b.Name] = append(buckets[b.Name], entry)
		}
		queues := map[string]trigger{}
		for _, q := range previous[n].Queues {
			queues[q.Name] = trigger{}
		}
		for _, q := range f.Queues {
			queues[q.Name] = q
		}
		for name, q := range queues {
			var out struct{ EventSourceMappings []struct{ UUID string } }
			source := []string{"--function-name", function, "--event-source-arn", arn("sqs", name)}
			if err := api.call(&out, append([]string{"lambda", "list-event-source-mappings"}, source...)...); err != nil {
				return err
			}
			if q.Name == "" {
				for _, m := range out.EventSourceMappings {
					if err := api.call(nil, "lambda", "delete-event-source-mapping", "--uuid", m.UUID); err != nil {
						return err
					}
				}
				continue
			}
			args := append([]string{"lambda", "create-event-source-mapping"}, source...)
			if len(out.EventSourceMappings) > 0 {
				args = []string{"lambda", "update-event-source-mapping", "--uuid", out.EventSourceMappings[0].UUID}
			}
			args = append(args, "--batch-size", strconv.Itoa(max(1, q.BatchSize)))
			if q.ReportFailures {
				args = append(args, "--function-response-types", "ReportBatchItemFailures")
			}
			if err := api.call(nil, args...); err != nil {
				return err
			}
		}
		if !active {
			if err := api.call(nil, "lambda", "delete-function", "--function-name", function); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
	}
	for name, events := range buckets {
		existing := object{}
		if err := api.call(&existing, "s3api", "get-bucket-notification-configuration", "--bucket", name); err != nil {
			return err
		}
		old, _ := existing["LambdaFunctionConfigurations"].([]any)
		for _, item := range old {
			entry, ok := item.(object)
			if ok && !strings.HasPrefix(fmt.Sprint(entry["Id"]), "bothy-") {
				events = append(events, entry)
			}
		}
		existing["LambdaFunctionConfigurations"] = events
		b, err := json.Marshal(existing)
		if err != nil {
			return err
		}
		if err = api.call(nil, "s3api", "put-bucket-notification-configuration", "--bucket", name, "--notification-configuration", string(b)); err != nil {
			return err
		}
	}
	for id := range obsolete {
		if err := api.call(nil, "apigateway", "delete-rest-api", "--rest-api-id", id); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

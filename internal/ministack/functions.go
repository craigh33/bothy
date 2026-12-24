package ministack

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/craigh33/bothy/internal/config"
)

func (api Client) functions(current, previous map[string]config.Function, archive string) error {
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
			args := []string{
				"lambda",
				"update-function-configuration",
				"--function-name",
				function,
				"--environment",
				string(env),
				"--timeout",
				strconv.Itoa(f.Timeout),
			}
			if err = api.Call(nil, "lambda", "get-function", "--function-name", function); errors.Is(err, os.ErrNotExist) {
				args[1] = "create-function"
				args = append(
					args,
					"--runtime",
					"provided.al2023",
					"--handler",
					"bootstrap",
					"--architectures",
					f.Architecture,
					"--zip-file",
					"fileb://"+archive,
					"--role",
					"arn:aws:iam::000000000000:role/bothy-lambda",
				)
			} else if err != nil {
				return err
			}
			if err = api.Call(nil, args...); err != nil {
				return err
			}
			if err = api.Call(nil, "lambda", "wait", "function-active-v2", "--function-name", function); err != nil {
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
			entry := object{
				"Id":                fmt.Sprintf("%s-%d", function, len(buckets[b.Name])),
				"LambdaFunctionArn": arn("lambda", "function:"+function),
				"Events":            []string{"s3:ObjectCreated:*"},
			}
			if b.Prefix != "" {
				entry["Filter"] = object{"Key": object{"FilterRules": []object{{"Name": "prefix", "Value": b.Prefix}}}}
			}
			buckets[b.Name] = append(buckets[b.Name], entry)
		}
		queues := map[string]config.Trigger{}
		for _, q := range previous[n].Queues {
			queues[q.Name] = config.Trigger{}
		}
		for _, q := range f.Queues {
			queues[q.Name] = q
		}
		for name, q := range queues {
			var out struct{ EventSourceMappings []struct{ UUID string } }
			source := []string{"--function-name", function, "--event-source-arn", arn("sqs", name)}
			if err := api.Call(&out, append([]string{"lambda", "list-event-source-mappings"}, source...)...); err != nil {
				return err
			}
			if q.Name == "" {
				for _, m := range out.EventSourceMappings {
					if err := api.Call(nil, "lambda", "delete-event-source-mapping", "--uuid", m.UUID); err != nil {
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
			if err := api.Call(nil, args...); err != nil {
				return err
			}
		}
		if !active {
			if err := api.Call(
				nil,
				"lambda",
				"delete-function",
				"--function-name",
				function,
			); err != nil &&
				!errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
	}
	for name, events := range buckets {
		existing := object{}
		if err := api.Call(&existing, "s3api", "get-bucket-notification-configuration", "--bucket", name); err != nil {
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
		if err = api.Call(
			nil,
			"s3api",
			"put-bucket-notification-configuration",
			"--bucket",
			name,
			"--notification-configuration",
			string(b),
		); err != nil {
			return err
		}
	}
	for id := range obsolete {
		if err := api.Call(
			nil,
			"apigateway",
			"delete-rest-api",
			"--rest-api-id",
			id,
		); err != nil &&
			!errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

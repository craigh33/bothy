package ministack

import (
	"encoding/json"
	"errors"
	"os"

	"github.com/craigh33/bothy/internal/project/config"
)

func (api Client) resources(c config.AWSConfig, functions map[string]config.Function) error {
	if err := api.createBuckets(c.Buckets, functions); err != nil {
		return err
	}
	for _, topic := range c.Topics {
		if err := api.Call(nil, "sns", "create-topic", "--name", topic); err != nil {
			return err
		}
	}
	for _, q := range c.Queues {
		if err := api.Call(
			nil,
			"sqs",
			"create-queue",
			"--queue-name",
			q,
			"--attributes",
			"VisibilityTimeout=360",
		); err != nil {
			return err
		}
	}
	if err := api.queuePolicies(c); err != nil {
		return err
	}
	if err := api.subscribe(c); err != nil {
		return err
	}
	for name, path := range c.Secrets {
		op, flag := "put-secret-value", "--secret-id"
		if err := api.Call(
			nil,
			"secretsmanager",
			"describe-secret",
			"--secret-id",
			name,
		); errors.Is(
			err,
			os.ErrNotExist,
		) {
			op, flag = "create-secret", "--name"
		} else if err != nil {
			return err
		}
		if err := api.Call(nil, "secretsmanager", op, flag, name, "--secret-string", "file://"+path); err != nil {
			return err
		}
	}
	return nil
}

func (api Client) createBuckets(names []string, functions map[string]config.Function) error {
	buckets := map[string]bool{}
	for _, name := range names {
		buckets[name] = true
	}
	for _, f := range functions {
		if f.Artifact != nil {
			buckets[f.ArtifactBucket()] = true
		}
	}
	for name := range buckets {
		err := api.Call(nil, "s3api", "head-bucket", "--bucket", name)
		if errors.Is(err, os.ErrNotExist) {
			err = api.Call(
				nil,
				"s3api",
				"create-bucket",
				"--bucket",
				name,
				"--create-bucket-configuration",
				"LocationConstraint="+region,
			)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (api Client) queuePolicies(c config.AWSConfig) error {
	policies := map[string][]string{}
	for _, sub := range c.Subscriptions {
		policies[sub.Queue] = append(policies[sub.Queue], arn("sns", sub.Topic))
	}
	for q, topics := range policies {
		var out struct {
			QueueURL string `json:"QueueUrl"`
		}
		if err := api.Call(&out, "sqs", "get-queue-url", "--queue-name", q); err != nil {
			return err
		}
		policy, err := json.Marshal(
			object{
				"Version": "2012-10-17",
				"Statement": []object{
					{
						"Effect":    "Allow",
						"Principal": object{"Service": "sns.amazonaws.com"},
						"Action":    "sqs:SendMessage",
						"Resource":  arn("sqs", q),
						"Condition": object{"ArnEquals": object{"aws:SourceArn": topics}},
					},
				},
			},
		)
		if err != nil {
			return err
		}
		attrs, err := json.Marshal(object{"Policy": string(policy)})
		if err != nil {
			return err
		}
		if err = api.Call(
			nil,
			"sqs",
			"set-queue-attributes",
			"--queue-url",
			out.QueueURL,
			"--attributes",
			string(attrs),
		); err != nil {
			return err
		}
	}
	return nil
}

func (api Client) subscribe(c config.AWSConfig) error {
	for _, sub := range c.Subscriptions {
		var out struct {
			SubscriptionArn string `json:"SubscriptionArn"`
		}
		if err := api.Call(
			&out,
			"sns",
			"subscribe",
			"--topic-arn",
			arn("sns", sub.Topic),
			"--protocol",
			"sqs",
			"--notification-endpoint",
			arn("sqs", sub.Queue),
			"--return-subscription-arn",
		); err != nil {
			return err
		}
		if sub.Filter == nil {
			sub.Filter = object{}
		}
		filter, err := json.Marshal(sub.Filter)
		if err != nil {
			return err
		}
		if err = api.Call(
			nil,
			"sns",
			"set-subscription-attributes",
			"--subscription-arn",
			out.SubscriptionArn,
			"--attribute-name",
			"FilterPolicy",
			"--attribute-value",
			string(filter),
		); err != nil {
			return err
		}
	}
	return nil
}

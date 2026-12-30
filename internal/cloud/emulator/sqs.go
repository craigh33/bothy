package emulator

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/aws/aws-sdk-go-v2/service/sqs/types"

	"github.com/craigh33/bothy/internal/cloud/queue"
)

type sqsQueue struct {
	api     *sqs.Client
	trigger queue.Trigger
	url     string
}

func newSQS(c client, t queue.Trigger) *sqsQueue {
	api := sqs.New(sqs.Options{
		BaseEndpoint: &c.endpoint, Region: "eu-west-1", HTTPClient: c.http, Retryer: aws.NopRetryer{},
		Credentials: aws.CredentialsProviderFunc(func(context.Context) (aws.Credentials, error) {
			return aws.Credentials{AccessKeyID: "test", SecretAccessKey: "test"}, nil
		}),
	})
	return &sqsQueue{api: api, trigger: t}
}

func (s *sqsQueue) Prepare(ctx context.Context) error {
	for _, name := range []string{s.trigger.Queue, s.trigger.Poison()} {
		_, err := s.api.CreateQueue(ctx, &sqs.CreateQueueInput{QueueName: &name})
		if err != nil {
			return errors.New("cannot create local SQS queue")
		}
	}
	return nil
}

func (s *sqsQueue) address(ctx context.Context, poison bool) (string, error) {
	if s.url != "" && !poison {
		return s.url, nil
	}
	name := s.trigger.Queue
	if poison {
		name = s.trigger.Poison()
	}
	out, err := s.api.GetQueueUrl(ctx, &sqs.GetQueueUrlInput{QueueName: &name})
	if err != nil || aws.ToString(out.QueueUrl) == "" {
		return "", errors.New("cannot find local SQS queue")
	}
	address := aws.ToString(out.QueueUrl)
	if !poison {
		s.url = address
	}
	return address, nil
}

func (s *sqsQueue) Publish(ctx context.Context, body []byte, poison bool) error {
	address, err := s.address(ctx, poison)
	if err != nil {
		return err
	}
	out, err := s.api.SendMessage(ctx, &sqs.SendMessageInput{QueueUrl: &address, MessageBody: aws.String(string(body))})
	if err != nil || aws.ToString(out.MessageId) == "" {
		return errors.New("local SQS publish failed")
	}
	return nil
}

func (s *sqsQueue) Pull(ctx context.Context) (queue.Message, error) {
	address, err := s.address(ctx, false)
	if err != nil {
		return queue.Message{}, err
	}
	result, err := s.api.ReceiveMessage(ctx, &sqs.ReceiveMessageInput{
		QueueUrl: &address, MaxNumberOfMessages: 1, VisibilityTimeout: queue.LeaseSeconds,
		MessageSystemAttributeNames: []types.MessageSystemAttributeName{"All"}, MessageAttributeNames: []string{"All"},
	})
	if err != nil {
		return queue.Message{}, errors.New("cannot receive from local SQS queue")
	}
	if len(result.Messages) == 0 {
		return queue.Message{}, nil
	}
	item := result.Messages[0]
	if len(result.Messages) != 1 || aws.ToString(item.MessageId) == "" || aws.ToString(item.ReceiptHandle) == "" ||
		item.Body == nil {
		return queue.Message{}, errors.New("invalid SQS delivery")
	}
	attrs := map[string]any{}
	for name, value := range item.MessageAttributes {
		attrs[name] = map[string]any{
			"dataType":    value.DataType,
			"stringValue": value.StringValue,
			"binaryValue": value.BinaryValue,
		}
	}
	record := map[string]any{
		"messageId":         item.MessageId,
		"receiptHandle":     item.ReceiptHandle,
		"body":              item.Body,
		"attributes":        item.Attributes,
		"messageAttributes": attrs,
		"md5OfBody":         item.MD5OfBody,
		"eventSource":       "aws:sqs",
		"awsRegion":         "eu-west-1",
		"eventSourceARN":    "arn:aws:sqs:eu-west-1:000000000000:" + s.trigger.Queue,
	}
	event, err := json.Marshal(map[string]any{"Records": []any{record}})
	return queue.Message{ID: *item.MessageId, Receipt: *item.ReceiptHandle, Body: []byte(*item.Body), Event: event}, err
}

func (s *sqsQueue) Acknowledge(ctx context.Context, m queue.Message) error {
	_, err := s.api.DeleteMessage(ctx, &sqs.DeleteMessageInput{QueueUrl: &s.url, ReceiptHandle: &m.Receipt})
	if err != nil {
		return errors.New("cannot acknowledge local SQS delivery")
	}
	return nil
}

package main

import (
	"context"
	"encoding/json"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-lambda-go/lambdacontext"
)

func main() {
	lambda.Start(handle)
}

func handle(ctx context.Context, event events.SQSEvent) (any, error) {
	if event.Records == nil {
		request, _ := lambdacontext.FromContext(ctx)
		b, err := json.Marshal(map[string]string{"requestId": request.AwsRequestID})
		return map[string]any{"statusCode": 200, "body": string(b)}, err
	}
	response := events.SQSEventResponse{}
	for _, record := range event.Records {
		var payload struct {
			Order string `json:"order"`
		}
		if record.EventSource != "aws:sqs" || json.Unmarshal([]byte(record.Body), &payload) != nil ||
			payload.Order == "" {
			response.BatchItemFailures = append(
				response.BatchItemFailures,
				events.SQSBatchItemFailure{ItemIdentifier: record.MessageId},
			)
		}
	}
	return response, nil
}

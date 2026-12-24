package main

import (
	"context"
	"encoding/json"

	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-lambda-go/lambdacontext"
)

func main() {
	lambda.Start(func(ctx context.Context) (map[string]any, error) {
		request, _ := lambdacontext.FromContext(ctx)
		b, err := json.Marshal(map[string]string{"requestId": request.AwsRequestID})
		return map[string]any{"statusCode": 200, "body": string(b)}, err
	})
}

package queue

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

// LeaseSeconds covers three 30 second invocations and acknowledgement.
const LeaseSeconds = 180

// Message contains the original payload and the provider event delivered to the handler.
// The CLI reports only the outcome. Keep payloads and receipt handles out of it.
type Message struct {
	ID      string
	Receipt string
	Body    []byte
	Event   []byte
}

type Broker interface {
	Prepare(context.Context) error
	Publish(ctx context.Context, body []byte, poison bool) error
	Pull(context.Context) (Message, error)
	Acknowledge(context.Context, Message) error
}

type Result struct {
	Service     string `json:"service"`
	Outcome     string `json:"outcome"`
	Attempts    int    `json:"attempts,omitempty"`
	Destination string `json:"destination,omitempty"`
}

const (
	Idle        = "idle"
	Delivered   = "delivered"
	Quarantined = "quarantined"
	Published   = "published"
)

// Deliver handles one leased message. An interrupted worker leaves it for redelivery.
func (t Trigger) Deliver(
	ctx context.Context,
	broker Broker,
	verify func() error,
	invoke func([]byte) (json.RawMessage, error),
) (Result, error) {
	message, err := broker.Pull(ctx)
	if err != nil {
		return Result{}, err
	}
	if message.ID == "" {
		return Result{Outcome: Idle}, nil
	}
	if message.Receipt == "" {
		return Result{}, errors.New("missing queue acknowledgement receipt")
	}
	result, err := t.attempt(ctx, message, verify, invoke)
	if err != nil {
		return Result{}, err
	}
	if err = verify(); err != nil {
		return Result{}, err
	}
	if result.Outcome == Quarantined {
		if err = broker.Publish(ctx, message.Body, true); err != nil {
			return Result{}, err
		}
	}
	if err = broker.Acknowledge(ctx, message); err != nil {
		return Result{}, err
	}
	return result, nil
}

func (t Trigger) attempt(
	ctx context.Context,
	message Message,
	verify func() error,
	invoke func([]byte) (json.RawMessage, error),
) (Result, error) {
	const maxAttempts = 3
	result := Result{Outcome: Quarantined, Destination: t.Poison()}
	for result.Attempts < maxAttempts {
		if ctx.Err() != nil {
			return Result{}, ctx.Err()
		}
		if err := verify(); err != nil {
			return Result{}, err
		}
		result.Attempts++
		response, invokeErr := invoke(message.Event)
		if ctx.Err() != nil {
			return Result{}, ctx.Err()
		}
		if invokeErr == nil && (t.Provider != SQS || batchSucceeded(response)) {
			result.Outcome = Delivered
			result.Destination = ""
			break
		}
		if result.Attempts < maxAttempts {
			select {
			case <-ctx.Done():
				return Result{}, ctx.Err()
			case <-time.After(time.Second):
			}
		}
	}
	return result, nil
}

// With one SQS record, any reported failure or ambiguous batch response fails the delivery.
func batchSucceeded(response json.RawMessage) bool {
	var batch struct {
		Failures []json.RawMessage `json:"batchItemFailures"`
		Status   int               `json:"statusCode"`
		Error    json.RawMessage   `json:"errorMessage"`
	}
	return json.Unmarshal(response, &batch) == nil && len(batch.Failures) == 0 && len(batch.Error) == 0 &&
		batch.Status < 400
}

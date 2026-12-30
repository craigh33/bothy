package queue_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/cloud/queue"
	mocks "github.com/craigh33/bothy/tests/mocks/queue"
)

type deliveryCase struct {
	name, outcome, actions string
	attempts               int
	fail                   bool
}

func TestDeliver(t *testing.T) {
	t.Parallel()
	for _, tc := range []deliveryCase{
		{"empty", "idle", "", 0, false},
		{"success", "delivered", "ack", 1, false},
		{"retry", "delivered", "ack", 2, false},
		{"partial", "quarantined", "send ack", 3, false},
		{"poison unavailable", "", "send", 0, true},
		{"lost acknowledgement", "", "ack", 0, true},
		{"interrupted", "", "", 0, true},
		{"replaced", "", "", 0, true},
	} {
		t.Run(tc.name, tc.run)
	}
}

func (tc deliveryCase) run(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var actions []string
	b := tc.broker(t, &actions)
	attempts := 0
	verify := func() error {
		if attempts > 0 && tc.name == "replaced" {
			return errors.New("workspace changed")
		}
		return nil
	}
	trigger := queue.Trigger{Provider: queue.SQS, Queue: "orders"}
	result, err := trigger.Deliver(ctx, b, verify, func(event []byte) (json.RawMessage, error) {
		if string(event) != "envelope" {
			t.Fatal("missing provider event")
		}
		attempts++
		switch tc.name {
		case "interrupted":
			cancel()
		case "partial", "poison unavailable":
			return json.RawMessage(`{"batchItemFailures":[{"itemIdentifier":"one"}]}`), nil
		case "retry":
			if attempts == 1 {
				return nil, errors.New("handler failed")
			}
		}
		return json.RawMessage(`{"batchItemFailures":[]}`), nil
	})
	if (err != nil) != tc.fail || result.Outcome != tc.outcome || result.Attempts != tc.attempts ||
		strings.Join(actions, " ") != tc.actions {
		t.Fatal(result, actions, err)
	}
	if result.Outcome == queue.Quarantined && result.Destination != "orders-poison" {
		t.Error(result)
	}
}

func (tc deliveryCase) broker(t *testing.T, actions *[]string) *mocks.MockBroker {
	t.Helper()
	msg := queue.Message{ID: "one", Receipt: "private", Body: []byte("order"), Event: []byte("envelope")}
	return &mocks.MockBroker{
		PullFunc: func(context.Context) (queue.Message, error) {
			if tc.name == "empty" {
				return queue.Message{}, nil
			}
			return msg, nil
		},
		PublishFunc: func(_ context.Context, data []byte, poison bool) error {
			*actions = append(*actions, "send")
			if !poison || string(data) != "order" {
				t.Fatal("poison payload changed")
			}
			if tc.name == "poison unavailable" {
				return errors.New("unavailable")
			}
			return nil
		},
		AcknowledgeFunc: func(_ context.Context, m queue.Message) error {
			*actions = append(*actions, "ack")
			if m.Receipt != msg.Receipt {
				t.Fatal("wrong receipt")
			}
			if tc.name == "lost acknowledgement" {
				return errors.New("cannot delete")
			}
			return nil
		},
	}
}

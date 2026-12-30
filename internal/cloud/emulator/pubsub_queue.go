package emulator

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/craigh33/bothy/internal/cloud/queue"
)

type pubsubQueue struct {
	client

	trigger queue.Trigger
}

const (
	topicPath        = "/v1/" + topics
	subscriptionPath = "/v1/" + subscriptions
)

func (p pubsubQueue) Prepare(ctx context.Context) error {
	for _, pair := range [][2]string{{p.trigger.Topic, p.trigger.Subscription}, {p.trigger.Poison(), p.trigger.Poison()}} {
		path := topicPath + pair[0]
		if err := p.create(ctx, path, path, "{}", ""); err != nil {
			return err
		}
		path = subscriptionPath + pair[1]
		topic := topics + pair[0]
		if err := p.create(ctx, path, path, `{"topic":"`+topic+`"}`, topic); err != nil {
			return err
		}
	}
	return nil
}

func (p pubsubQueue) Publish(ctx context.Context, body []byte, poison bool) error {
	topic := p.trigger.Topic
	if poison {
		topic = p.trigger.Poison()
	}
	var response struct {
		IDs []string `json:"messageIds"`
	}
	err := p.post(
		ctx,
		topicPath+topic+":publish",
		map[string]any{"messages": []any{map[string][]byte{"data": body}}},
		&response,
	)
	if err != nil {
		return err
	}
	if len(response.IDs) != 1 || response.IDs[0] == "" {
		return errors.New("missing Pub/Sub publish confirmation")
	}
	return nil
}

func (p pubsubQueue) Pull(ctx context.Context) (queue.Message, error) {
	var result struct {
		Messages []struct {
			Receipt string          `json:"ackId"`
			Message json.RawMessage `json:"message"`
		} `json:"receivedMessages"`
	}
	path := subscriptionPath + p.trigger.Subscription
	if err := p.post(
		ctx,
		path+":pull",
		map[string]any{"maxMessages": 1, "returnImmediately": true},
		&result,
	); err != nil {
		return queue.Message{}, err
	}
	if len(result.Messages) == 0 {
		return queue.Message{}, nil
	}
	received := result.Messages[0]
	var msg struct {
		ID   string `json:"messageId"`
		Data []byte `json:"data"`
		Time string `json:"publishTime"`
	}
	if len(result.Messages) != 1 || json.Unmarshal(received.Message, &msg) != nil || msg.ID == "" ||
		received.Receipt == "" {
		return queue.Message{}, errors.New("invalid Pub/Sub delivery")
	}
	lease := map[string]any{"ackIds": []string{received.Receipt}, "ackDeadlineSeconds": queue.LeaseSeconds}
	if err := p.post(ctx, path+":modifyAckDeadline", lease, nil); err != nil {
		return queue.Message{}, err
	}
	event, err := json.Marshal(map[string]any{
		"id": msg.ID, "specversion": "1.0", "time": msg.Time, "type": "google.cloud.pubsub.topic.v1.messagePublished",
		"source": "//pubsub.googleapis.com/" + topics + p.trigger.Topic, "datacontenttype": "application/json",
		"data": map[string]any{"message": received.Message, "subscription": subscriptions + p.trigger.Subscription},
	})
	return queue.Message{ID: msg.ID, Receipt: received.Receipt, Body: msg.Data, Event: event}, err
}

func (p pubsubQueue) Acknowledge(ctx context.Context, m queue.Message) error {
	return p.post(
		ctx,
		subscriptionPath+p.trigger.Subscription+":acknowledge",
		map[string][]string{"ackIds": {m.Receipt}},
		nil,
	)
}

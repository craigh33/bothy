package emulator

import (
	"context"
	"encoding/xml"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strconv"

	"github.com/craigh33/bothy/internal/cloud/queue"
)

type azureQueue struct {
	client

	trigger queue.Trigger
}

type storageMessage struct {
	XMLName xml.Name `xml:"QueueMessage"`
	ID      string   `xml:"MessageId,omitempty"`
	Receipt string   `xml:"PopReceipt,omitempty"`
	Text    string   `xml:"MessageText"`
}

const messagesPath = "/messages"

func (a azureQueue) Prepare(ctx context.Context) error {
	for _, name := range []string{a.trigger.Queue, a.trigger.Poison()} {
		if _, err := a.exchange(ctx, http.MethodPut, accountPath+name, nil); err != nil {
			return err
		}
	}
	return nil
}

func (a azureQueue) Publish(ctx context.Context, body []byte, poison bool) error {
	name := a.trigger.Queue
	if poison {
		name = a.trigger.Poison()
	}
	raw, err := xml.Marshal(storageMessage{Text: string(body)})
	if err != nil {
		return errors.New("invalid queue message")
	}
	const maxSize = 64 << 10
	if len(raw) > maxSize {
		return errors.New("local Azure queue message exceeds 64 KiB after XML encoding")
	}
	_, err = a.exchange(ctx, http.MethodPost, accountPath+name+messagesPath, raw)
	return err
}

var storageID = regexp.MustCompile("^[a-zA-Z0-9-]+$")

func (a azureQueue) Pull(ctx context.Context) (queue.Message, error) {
	path := accountPath + a.trigger.Queue + messagesPath + "?numofmessages=1&visibilitytimeout=" + strconv.Itoa(
		queue.LeaseSeconds,
	)
	raw, err := a.exchange(ctx, http.MethodGet, path, nil)
	if err != nil {
		return queue.Message{}, err
	}
	var list struct {
		XMLName  xml.Name         `xml:"QueueMessagesList"`
		Messages []storageMessage `xml:"QueueMessage"`
	}
	if xml.Unmarshal(raw, &list) != nil || len(list.Messages) > 1 {
		return queue.Message{}, errors.New("invalid Azure queue response")
	}
	if len(list.Messages) == 0 {
		return queue.Message{}, nil
	}
	m := list.Messages[0]
	if !storageID.MatchString(m.ID) || m.Receipt == "" {
		return queue.Message{}, errors.New("invalid Azure queue receipt")
	}
	return queue.Message{ID: m.ID, Receipt: m.Receipt, Body: []byte(m.Text), Event: []byte(m.Text)}, nil
}

func (a azureQueue) Acknowledge(ctx context.Context, m queue.Message) error {
	path := accountPath + a.trigger.Queue + messagesPath + "/" + m.ID + "?popreceipt=" + url.QueryEscape(m.Receipt)
	_, err := a.exchange(ctx, http.MethodDelete, path, nil)
	return err
}

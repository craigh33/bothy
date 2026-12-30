package emulator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/craigh33/bothy/internal/cloud/queue"
)

// Queue binds a trigger to a verified, dynamically published loopback port.
func Queue(t queue.Trigger, port int, key []byte) (queue.Broker, error) {
	const maxPort = 65535
	if port <= 0 || port > maxPort {
		return nil, errors.New("missing local queue binding")
	}
	address := fmt.Sprintf("127.0.0.1:%d", port)
	// Pin every connection, including SDK requests, to the inspected Docker binding.
	transport := &http.Transport{
		DisableKeepAlives: true,
		DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
			if addr != address {
				return nil, errors.New("unexpected queue endpoint")
			}
			var dialer net.Dialer
			return dialer.DialContext(ctx, "tcp4", address)
		},
	}
	c := client{
		endpoint: "http://" + address,
		http: &http.Client{Timeout: 10 * time.Second, Transport: transport,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	}
	switch t.Provider {
	case queue.SQS:
		return newSQS(c, t), nil
	case queue.PubSub:
		return pubsubQueue{client: c, trigger: t}, nil
	case queue.Azurite:
		if len(key) == 0 {
			return nil, errors.New("missing local queue account")
		}
		c.key = key
		return azureQueue{client: c, trigger: t}, nil
	default:
		return nil, errors.New("unsupported local queue")
	}
}

func (c client) exchange(ctx context.Context, method, path string, body []byte) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.endpoint+path, strings.NewReader(string(body)))
	if err != nil {
		return nil, errors.New("invalid emulator operation")
	}
	if len(c.key) > 0 {
		if len(body) > 0 {
			req.Header.Set("Content-Type", "application/xml")
		}
		c.authorize(req)
	} else {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, errors.New("cannot reach local queue emulator")
	}
	defer resp.Body.Close()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return nil, fmt.Errorf("queue emulator returned HTTP %d", resp.StatusCode)
	}
	const maxResponse = 2 << 20
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil || len(raw) > maxResponse {
		return nil, errors.New("cannot read queue response")
	}
	return raw, nil
}

func (c client) post(ctx context.Context, path string, request any, out any) error {
	data, err := json.Marshal(request)
	if err != nil {
		return errors.New("invalid Pub/Sub request")
	}
	raw, err := c.exchange(ctx, http.MethodPost, path, data)
	if err != nil {
		return err
	}
	if out != nil && json.Unmarshal(raw, out) != nil {
		return errors.New("invalid Pub/Sub response")
	}
	return nil
}

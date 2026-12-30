// Package emulator creates declared resources through workspace-local service tunnels.
package emulator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/project/config"
)

const (
	project       = "projects/" + config.CloudProject
	topics        = project + "/topics/"
	subscriptions = project + "/subscriptions/"
	bucketPath    = "/storage/v1/b"
	account       = "bothylocal"
	accountPath   = "/" + account + "/"
)

type client struct {
	endpoint string
	key      []byte
	http     *http.Client
}

// Provision runs after the emulator is ready, before any application or job starts.
func Provision(target *cluster.Target, service string, r config.CloudResources) error {
	if err := r.Validate(service); err != nil {
		return err
	}
	c := client{http: &http.Client{
		Timeout:       10 * time.Second,
		Transport:     &http.Transport{DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
	if service == config.Azurite {
		raw, err := target.Commands.Output(
			target.Kube("get", "secret", config.AzuriteSecretName, "-o", "jsonpath={.data.AZURITE_ACCOUNTS}"),
		)
		if err != nil {
			return errors.New("cannot read the Azurite workspace Secret")
		}
		c.key, err = accountKey(raw)
		if err != nil {
			return err
		}
	}
	var ports []int
	if len(r.Containers) > 0 {
		ports = append(ports, config.BlobPort)
	}
	if len(r.Queues) > 0 {
		ports = append(ports, config.QueuePort)
	}
	if service != config.Azurite {
		ports = append(ports, config.Services()[service].Ports[0].Port)
	}
	for _, port := range ports {
		endpoint, stop, err := target.Tunnel(service, strconv.Itoa(port))
		if err != nil {
			return err
		}
		c.endpoint = endpoint
		err = c.ensure(service, port, r)
		stop()
		if err != nil {
			return fmt.Errorf("provision %s: %w", service, err)
		}
	}
	return nil
}

func (c client) ensure(service string, port int, r config.CloudResources) error {
	switch service {
	case config.GCS:
		for _, bucket := range r.Buckets {
			if err := c.create(context.Background(),
				bucketPath+"/"+bucket,
				bucketPath+"?project="+config.CloudProject,
				`{"name":"`+bucket+`"}`,
				"",
			); err != nil {
				return fmt.Errorf("bucket %s: %w", bucket, err)
			}
		}
	case config.PubSub:
		for _, topic := range r.Topics {
			path := "/v1/" + topics + topic
			if err := c.create(context.Background(), path, path, "{}", ""); err != nil {
				return fmt.Errorf("topic %s: %w", topic, err)
			}
		}
		for _, sub := range slices.Sorted(maps.Keys(r.Subscriptions)) {
			path := "/v1/" + subscriptions + sub
			topic := topics + r.Subscriptions[sub]
			if err := c.create(context.Background(), path, path, `{"topic":"`+topic+`"}`, topic); err != nil {
				return fmt.Errorf("subscription %s: %w", sub, err)
			}
		}
	case config.Azurite:
		return c.storage(port, r)
	}
	return nil
}

// create only writes on a confirmed absence. In particular, never replace a subscription with pending messages.
func (c client) create(ctx context.Context, lookup, path, body, topic string) error {
	result, err := c.request(ctx, http.MethodGet, lookup, "")
	if err != nil {
		return err
	}
	if result.StatusCode == http.StatusNotFound {
		_ = result.Body.Close()
		method := http.MethodPut
		if strings.HasPrefix(path, bucketPath) {
			method = http.MethodPost
		}
		result, err = c.request(ctx, method, path, body)
		if err != nil {
			return err
		}
	}
	defer result.Body.Close()
	if result.StatusCode < http.StatusOK || result.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("emulator returned HTTP %d", result.StatusCode)
	}
	if topic != "" {
		var sub struct {
			Topic      string `json:"topic"`
			PushConfig struct {
				PushEndpoint string `json:"pushEndpoint"`
			} `json:"pushConfig"`
		}
		const maxResponse = 64 << 10
		if json.NewDecoder(io.LimitReader(result.Body, maxResponse)).Decode(&sub) != nil || sub.Topic != topic ||
			sub.PushConfig.PushEndpoint != "" {
			return errors.New("expected a pull subscription on the declared topic, choose another subscription name")
		}
	}
	return nil
}

func (c client) request(ctx context.Context, method, path, body string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.endpoint+path, strings.NewReader(body))
	if err != nil {
		return nil, err
	}
	if len(c.key) > 0 {
		c.authorize(req)
	} else {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, errors.New("cannot reach workspace emulator")
	}
	return resp, nil
}

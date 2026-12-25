// Package unleash provisions feature flags in the local Unleash instance.
package unleash

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"time"
)

type object = map[string]any

type feature struct {
	Environments []struct {
		Name       string   `json:"name"`
		Enabled    bool     `json:"enabled"`
		Strategies []object `json:"strategies"`
	} `json:"environments"`
}

// Seed creates missing flags and preserves changes made in the Unleash UI.
func Seed(endpoint string, flags map[string]bool) error {
	const timeout = 20 * time.Second
	client := http.Client{Timeout: timeout}
	base := endpoint + "/api/admin/projects/default/features"
	ctx := context.Background()
	for name, on := range flags {
		path := base + "/" + url.PathEscape(name)
		flag, err := getFeature(ctx, &client, path)
		fresh := errors.Is(err, fs.ErrNotExist)
		if fresh {
			if err := post(ctx, &client, base, object{"name": name, "type": "release"}); err != nil {
				return err
			}
			flag, err = getFeature(ctx, &client, path)
		}
		if err != nil {
			return err
		}
		if err := flag.configure(ctx, &client, path, fresh && on); err != nil {
			return err
		}
	}
	return nil
}

func (f *feature) configure(ctx context.Context, client *http.Client, path string, enable bool) error {
	dev := path + "/environments/development/"
	for _, e := range f.Environments {
		if e.Name != "development" || e.Enabled || len(e.Strategies) > 0 {
			continue
		}
		if err := post(ctx, client, dev+"strategies", object{"name": "default", "parameters": object{}}); err != nil {
			return err
		}
	}
	if enable {
		return post(ctx, client, dev+"on", nil)
	}
	return nil
}

func getFeature(ctx context.Context, client *http.Client, path string) (*feature, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("get Unleash feature %s: %w", path, fs.ErrNotExist)
	}
	if res.StatusCode/100 != 2 {
		return nil, fmt.Errorf("configure Unleash %s: %s", path, res.Status)
	}
	var flag feature
	if err := json.NewDecoder(res.Body).Decode(&flag); err != nil {
		return nil, err
	}
	return &flag, nil
}

func post(ctx context.Context, client *http.Client, path string, data object) error {
	body, err := json.Marshal(data)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode/100 != 2 {
		return fmt.Errorf("configure Unleash %s: %s", path, res.Status)
	}
	return nil
}

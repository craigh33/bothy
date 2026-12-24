// Package unleash provisions feature flags in the local Unleash instance.
package unleash

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"time"
)

type object = map[string]any

// Seed reconciles feature flags with the configured enabled states.
func Seed(endpoint string, flags map[string]bool) error {
	client := http.Client{Timeout: 20 * time.Second}
	base := endpoint + "/api/admin/projects/default/features"
	post := func(path string, data object) error {
		body, err := json.Marshal(data)
		if err != nil {
			return err
		}
		res, err := client.Post(path, "application/json", bytes.NewReader(body))
		if err != nil {
			return err
		}
		defer func() { _ = res.Body.Close() }()
		if res.StatusCode/100 != 2 {
			return fmt.Errorf("configure Unleash %s: %s", path, res.Status)
		}
		return nil
	}
	for name, on := range flags {
		path := base + "/" + url.PathEscape(name)
		res, err := client.Get(path)
		if err != nil {
			return err
		}
		fresh := res.StatusCode == 404
		if fresh {
			_ = res.Body.Close()
			if err = post(base, object{"name": name, "type": "release"}); err != nil {
				return err
			}
			res, err = client.Get(path)
			if err != nil {
				return err
			}
		}
		if res.StatusCode/100 != 2 {
			_ = res.Body.Close()
			return fmt.Errorf("configure Unleash %s: %s", name, res.Status)
		}
		var flag struct {
			Environments []struct {
				Name       string
				Enabled    bool
				Strategies []object
			}
		}
		err = json.NewDecoder(res.Body).Decode(&flag)
		_ = res.Body.Close()
		if err != nil {
			return err
		}
		dev := path + "/environments/development/"
		for _, e := range flag.Environments {
			if e.Name == "development" && !e.Enabled && len(e.Strategies) == 0 {
				if err = post(dev+"strategies", object{"name": "default", "parameters": object{}}); err != nil {
					return err
				}
			}
		}
		if fresh && on {
			if err = post(dev+"on", nil); err != nil {
				return err
			}
		}
	}
	return nil
}

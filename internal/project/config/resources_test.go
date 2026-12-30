package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCloudResources(t *testing.T) {
	for _, tt := range []struct {
		name, addon string
		valid       bool
	}{
		{"buckets", "gcs: {resources: {buckets: [website, uploads]}}", true},
		{"subscription", "pubsub: {resources: {topics: [orders], subscriptions: {worker: orders}}}", true},
		{"storage", "azurite: {ports: [], resources: {containers: [files], queues: [orders]}}", true},
		{"wrong service", "gcs: {resources: {queues: [orders]}}", false},
		{"unknown topic", "pubsub: {resources: {topics: [orders], subscriptions: {worker: shipping}}}", false},
		{"incomplete", "azurite: {resources: {}}", false},
		{"invalid name", "gcs: {resources: {buckets: ['../private']}}", false},
		{"duplicate", "gcs: {resources: {buckets: [files, files]}}", false},
		{"reserved", "pubsub: {resources: {topics: [goog-orders]}}", false},
		{"hyphens", "azurite: {resources: {queues: [one--two]}}", false},
		{"short", "azurite: {resources: {containers: [ab]}}", false},
		{"custom", "gcs: {image: nginx, resources: {buckets: [orders]}}", false},
		{"unrelated", "postgres: {resources: {buckets: [orders]}}", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "bothy.yaml")
			body := "name: cloud\nprojects: {api: {image: example/api}}\naddons: {" + tt.addon + "}\n"
			if err := os.WriteFile(file, []byte(body), 0600); err != nil {
				t.Fatal(err)
			}
			cfg, err := Read(file, false)
			if err == nil {
				err = cfg.Resolve(Options{File: file})
			}
			if (err == nil) != tt.valid {
				t.Fatal(err)
			}
			if tt.valid && len(cfg.LocalResources()) != 1 {
				t.Fatal(cfg.Addons)
			}
		})
	}
}

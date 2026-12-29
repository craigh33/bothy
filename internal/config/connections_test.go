package config

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestExistingConnection(t *testing.T) {
	file := filepath.Join(t.TempDir(), "bothy.yaml")
	const spec = `connections:
  orders-db:
    secret: orders-client
    keys: {MONGODB_URI: uri}
projects:
  api: {image: shop, connect: [orders-db]}
jobs:
  migrate: {image: schema, when: [api], connect: [orders-db]}
`
	if err := os.WriteFile(file, []byte(spec), 0600); err != nil {
		t.Fatal(err)
	}
	override := []byte("connections: {orders-db: {secret: dev.orders, keys: {MONGODB_URI: private-uri}}}")
	if err := os.WriteFile(filepath.Join(filepath.Dir(file), "bothy.local.yaml"), override, 0600); err != nil {
		t.Fatal(err)
	}
	c, err := Read(file, false)
	if err != nil {
		t.Fatal(err)
	}
	if err = c.Resolve(Options{File: file}); err != nil {
		t.Fatal(err)
	}
	if len(c.Addons) != 0 || len(c.Secrets) != 0 || len(c.Databases) != 0 {
		t.Fatal("external connection provisioned resources")
	}
	expected := []any{
		object{
			"name":      "MONGODB_URI",
			"valueFrom": object{"secretKeyRef": object{"name": "dev.orders", "key": "private-uri"}},
		},
	}
	for _, p := range []*Project{c.Projects["api"], c.Jobs["migrate"]} {
		if !reflect.DeepEqual(p.Container["env"], expected) {
			t.Fatal(p.Container)
		}
	}
}

func TestConflictingConnections(t *testing.T) {
	for _, tc := range []struct{ name, spec string }{
		{"unknown", "projects: {api: {image: shop, connect: [missing]}}"},
		{"reserved", "connections: {postgres: {secret: orders, keys: {DB: uri}}}"},
		{"linked", "external: {orders: {owner: linked, context: remote, namespace: other, deployment: db}}"},
		{"addon", "addons: {orders: {image: mongo}}"},
		{"same secret", "secrets: {client: ./secret.env}"},
		{"missing key", "connections: {orders: {secret: client, keys: null}}"},
		{"invalid variable", "connections: {orders: {secret: client, keys: {'BAD VAR': uri}}}"},
		{"duplicate", "projects: {api: {image: shop, connect: [orders,orders]}}"},
		{"env", "projects: {api: {image: shop, connect: [orders], env: {DB: override}}}"},
		{"nested env", "projects: {api: {image: shop, connect: [orders], container: {env: [{name: DB, value: override}]}}}"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "bothy.yaml")
			const spec = "projects: {api: {image: shop, connect: [orders]}}\nconnections: {orders: {secret: client, keys: {DB: uri}}}\n"
			if err := os.WriteFile(file, []byte(spec), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(
				filepath.Join(filepath.Dir(file), "bothy.local.yaml"),
				[]byte(tc.spec),
				0600,
			); err != nil {
				t.Fatal(err)
			}
			c, err := Read(file, false)
			if err != nil {
				t.Fatal(err)
			}
			if err = c.Resolve(Options{File: file}); err == nil {
				t.Fatal("accepted ambiguous or incomplete connection")
			}
		})
	}
}

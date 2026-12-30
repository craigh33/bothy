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
		{"local mongo", "connections: {orders: {secret: bothy-mongodb}}"},
		{"mongo bootstrap", "connections: {orders: {secret: bothy-mongodb-bootstrap}}"},
		{"mysql root", "connections: {orders: {secret: bothy-mysql-root}}"},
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

func TestTeamEndpoint(t *testing.T) {
	ep := Endpoint{Variable: "PAYMENTS_URL", URL: "https://payments.dev.example.com", Service: "payments"}
	ref := Connection{
		Endpoint:  &ep,
		CheckPath: "/health/payments",
		Secret:    "payments-client",
		Keys:      map[string]string{"PAYMENTS_TOKEN": "token"},
	}
	external := ExternalWorkloads{"payments": {Owner: OwnerLinked}}
	svc, err := ref.resolve(external)
	if err != nil || svc.Env[ep.Variable] != ep.URL || svc.SecretKeys["PAYMENTS_TOKEN"] != "token" {
		t.Fatal(svc, err)
	}
	if _, err = ref.resolve(nil); err == nil {
		t.Fatal("missing external service")
	}
	ref.Keys[ep.Variable] = "other"
	if _, err = ref.resolve(external); err == nil {
		t.Fatal("duplicate endpoint variable")
	}
	ref.Secret, ref.Keys = "", nil
	if _, err = ref.resolve(external); err != nil {
		t.Fatal(err)
	}
	ref.CheckPath = "//external.invalid"
	if _, err = ref.resolve(external); err == nil {
		t.Fatal("invalid check path")
	}
	for _, value := range []string{"http://internal", "https://", "https://user:pass@team", "https://team?a=b", "https://team#token", "https://team:99999"} {
		ep.URL = value
		if err := ep.validate(external); err == nil {
			t.Fatalf("accepted %s", value)
		}
	}
}

func TestComposeConnections(t *testing.T) {
	file := filepath.Join(t.TempDir(), "bothy.yaml")
	const project = `name: shop
compose:
  files: [compose.yaml]
  connect: {api: [payments]}
connections:
  payments:
`
	for _, value := range []string{"secret: unsafe", "endpoint: {variable: URL, url: http://example.com}", "endpoint: {variable: URL, url: https://example.com?token=test}", "endpoint: {variable: URL, url: https://example.com}"} {
		if err := os.WriteFile(file, []byte(project+"    "+value), 0600); err != nil {
			t.Fatal(err)
		}
		c, err := Read(file, false)
		if value == "endpoint: {variable: URL, url: https://example.com}" {
			if err != nil || len(c.Compose.Links["api"]) != 1 || c.Compose.Links["api"][0].Variable != "URL" {
				t.Fatal("missing connection", err)
			}
		} else if err == nil {
			t.Fatal("unsafe connection accepted")
		}
	}
}

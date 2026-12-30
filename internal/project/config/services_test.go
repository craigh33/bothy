package config

import (
	"strings"
	"testing"
)

func TestServices(t *testing.T) {
	first := Services()
	first[Postgres].Ports[0].Local = 1
	first[Postgres].Env["PGHOST"] = "elsewhere"
	delete(first[Postgres].SecretKeys, "PGUSER")
	delete(first, Valkey)

	next := Services()
	db := next[Postgres]
	if db.Ports[0].Local != 5432 || db.Env["PGHOST"] != "postgres" || db.SecretKeys["PGUSER"] != "PGUSER" {
		t.Fatalf("mutated service defaults: %+v", db)
	}
	if _, ok := next[Valkey]; !ok {
		t.Fatal("missing valkey")
	}
}

func TestCloudServices(t *testing.T) {
	services := Services()
	for name, provider := range map[string]string{Ministack: "aws", "gcs": "gcp", "pubsub": "gcp", "azurite": "azure"} {
		s := services[name]
		if s.Provider != provider {
			t.Errorf("provider for %s = %q, want %q", name, s.Provider, provider)
		}
		if name != Ministack && !strings.Contains(s.Image, "@sha256:") {
			t.Errorf("missing digest for %s", name)
		}
		for _, port := range s.Ports {
			if port.Port != port.Local {
				t.Errorf("%s: unexpected forward %v", name, port)
			}
		}
	}
}

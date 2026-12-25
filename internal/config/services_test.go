package config

import "testing"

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

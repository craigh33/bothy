package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/stack"
)

func TestDatabaseCommand(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	home := t.TempDir()
	w := workspace{home: home, dir: filepath.Join(home, "stacks", "aaaaaaaaaaaa")}
	dir := filepath.Join(w.dir, "snapshots", "shop")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "baseline.pgc")
	if err := os.WriteFile(file, []byte("existing"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := stack.Save(filepath.Join(w.dir, "state.json"), state{Name: "shop", Path: "a", Namespace: "bothy-aaaaaaaaaaaa"}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, op, db string
		cmd          databaseCommand
		want         string
	}{
		{"unsupported service", "connect", "shop", databaseCommand{service: "unknown"}, "choose postgres"},
		{"mysql dump", "snapshot", "shop", databaseCommand{service: "mysql"}, "connect only"},
		{"isolated spatial dump", "restore", "shop", databaseCommand{service: "postgis", name: "baseline", replace: true}, "postgis-snapshots"},
		{"invalid name", "snapshot", "shop", databaseCommand{name: "../x"}, "snapshot name"},
		{"invalid database", "snapshot", "../x", databaseCommand{name: "copy"}, "database name"},
		{"missing input", "seed", "shop", databaseCommand{}, "--input"},
		{"mixed paths", "restore", "shop", databaseCommand{name: "copy", input: file, replace: true}, "--name"},
		{"no consent", "restore", "shop", databaseCommand{name: "baseline"}, "--replace"},
		{"wrong operation", "seed", "shop", databaseCommand{from: "a"}, "--from"},
		{"unknown source", "restore", "shop", databaseCommand{name: "baseline", from: "other", replace: true}, "unknown workspace"},
		{"existing", "snapshot", "shop", databaseCommand{name: "baseline"}, "already exists"},
		{"failed dump", "snapshot", "shop", databaseCommand{name: "partial"}, "kubectl"},
		{"bad flags", "snapshots", "shop", databaseCommand{replace: true}, "unexpected"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.cmd.run(&w, []string{tc.op, tc.db})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatal(err)
			}
		})
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Fatal(entries, err)
	}
	if data, err := os.ReadFile(file); err != nil || string(data) != "existing" {
		t.Fatal(string(data), err)
	}
	other := workspace{home: home, dir: filepath.Join(home, "stacks", "bbbbbbbbbbbb")}
	restore := databaseCommand{name: "baseline", replace: true}
	if err := restore.run(&other, []string{"restore", "shop"}); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	restore.from = "shop"
	if err := restore.run(&other, []string{"restore", "shop"}); err == nil || !strings.Contains(err.Error(), "custom-format") {
		t.Fatal(err)
	}
}

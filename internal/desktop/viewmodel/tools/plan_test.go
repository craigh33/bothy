package tools

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/workspace"
)

func TestPrepare(t *testing.T) {
	t.Chdir(t.TempDir())
	dir, outside := t.TempDir(), t.TempDir()
	w := workspace.Workspace{File: filepath.Join(dir, "bothy.yaml")}
	w.Namespace = "bothy-" + workspace.ID(w.File, "")
	w.State.Namespace = w.Namespace
	catalog := Catalog(w, "postgres")
	archive := filepath.Join(outside, "before edit.pgc")
	configs := []string{"dev", filepath.Join(outside, "shared"), "local"}
	separator := string(filepath.ListSeparator)
	for _, tc := range []struct {
		id, key, value, want string
	}{
		{app.OpenProject, file, "other.yaml", filepath.Join(dir, "other.yaml")},
		{app.Init, directory, "api", filepath.Join(dir, "api")},
		{app.SnapshotDB, output, "backup.pgc", filepath.Join(dir, "backup.pgc")},
		{app.SnapshotDB, output, archive, archive},
		{app.SnapshotDB, output, "", ""},
		{app.Seed, input, "data/start.sql", filepath.Join(dir, "data/start.sql")},
		{app.Restore, input, archive, archive},
		{app.Up, kubeconfig, strings.Join(configs, separator),
			strings.Join([]string{filepath.Join(dir, "dev"), configs[1], filepath.Join(dir, "local")}, separator)},
	} {
		t.Run(tc.id+" "+tc.value, func(t *testing.T) {
			tool := app.SearchTools(catalog, tc.id)[0]
			values := map[string]string{tc.key: tc.value}
			plan, err := Prepare(w, tool, values)
			if err != nil {
				t.Fatal(err)
			}
			if plan.Value(tc.key) != tc.want || values[tc.key] != tc.value {
				t.Errorf("reviewing %q, want %q, form value %q", plan.Value(tc.key), tc.want, values[tc.key])
			}
			if got := Review(w, tool, plan); !strings.Contains(got, tc.want) {
				t.Errorf("missing %q in %q", tc.want, got)
			}
		})
	}
	tool := app.SearchTools(catalog, app.SnapshotDB)[0]
	if _, err := Prepare(w, tool, map[string]string{output: outside + string(filepath.Separator)}); err == nil {
		t.Fatal("accepted a snapshot folder without a filename")
	}
	if _, err := os.Stat(archive); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("preparing a snapshot must leave its destination untouched")
	}
}

func TestPrepareCompose(t *testing.T) {
	w := workspace.Workspace{}
	dir := t.TempDir()
	tool := app.SearchTools(Catalog(w, ""), app.Init)[0]
	values := map[string]string{directory: dir, compose: "compose.yaml"}
	plan, err := Prepare(w, tool, values)
	if err != nil || plan.Value(compose) != filepath.Join(dir, "compose.yaml") {
		t.Fatal(plan.Value(compose), err)
	}
}

func TestReview(t *testing.T) {
	w := workspace.Workspace{File: filepath.Join(t.TempDir(), "bothy.yaml")}
	w.Namespace = "bothy-" + workspace.ID(w.File, "review")
	w.State = workspace.State{Name: "shop", Environment: "review", Namespace: w.Namespace, Cluster: "dev-local"}
	tool := app.SearchTools(Catalog(w, "postgis"), "db restore")[0]
	plan, err := Prepare(w, tool, map[string]string{"name": "before-edit"})
	if err != nil {
		t.Fatal(err)
	}
	message := Review(w, tool, plan)
	for _, value := range []string{tool.Confirm, w.File, "shop@review", "dev-local", "postgis", "Database   app", "before-edit"} {
		if !strings.Contains(message, value) {
			t.Errorf("missing %q in %q", value, message)
		}
	}
}

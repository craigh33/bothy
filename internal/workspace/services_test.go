package workspace

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"testing"
)

func TestSetServices(t *testing.T) {
	w := Workspace{Home: t.TempDir(), File: filepath.Join(t.TempDir(), "bothy.yaml")}
	if err := os.WriteFile(w.File, []byte("projects: {web: {}, worker: {}}"), 0600); err != nil {
		t.Fatal(err)
	}
	launch, err := w.Open("preview", "", true)
	if err != nil {
		t.Fatal(err)
	}
	defer launch.Close()
	if overrides, err := w.ServiceOverrides(); err != nil || len(overrides) != 0 {
		t.Fatal(overrides, err)
	}
	for _, tc := range []struct {
		mode  string
		names []string
		want  map[string]bool
	}{
		{"enable", []string{"web", "worker"}, map[string]bool{"web": true, "worker": true}},
		{"disable", []string{"worker"}, map[string]bool{"web": true, "worker": false}},
		{"reset", []string{"web"}, map[string]bool{"worker": false}},
		{"reset", nil, map[string]bool{}},
	} {
		if err := w.SetServices(tc.names, tc.mode); err != nil {
			t.Fatal(err)
		}
		if got, err := w.ServiceOverrides(); err != nil || !maps.Equal(got, tc.want) {
			t.Fatalf("%s %v: got %v, want %v, error %v", tc.mode, tc.names, got, tc.want, err)
		}
	}
	if _, err := os.Stat(w.StatePath); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("switches should leave state.json untouched")
	}
	info, err := os.Stat(filepath.Join(w.DataDir, ServicesFile))
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("expected a private overrides file, got %v, %v", info, err)
	}
}

func TestSetServicesConcurrent(t *testing.T) {
	w := Workspace{DataDir: t.TempDir()}
	names := []string{"api", "web", "worker", "scheduler"}
	errs := make(chan error, len(names))
	for _, name := range names {
		go func() { errs <- w.SetServices([]string{name}, "enable") }()
	}
	for range names {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
	got, err := w.ServiceOverrides()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if !got[name] {
			t.Errorf("lost update for %s", name)
		}
	}
}

func TestSetServicesInvalid(t *testing.T) {
	w := Workspace{DataDir: t.TempDir()}
	if w.SetServices(nil, "disable") == nil || w.SetServices([]string{"web"}, "invalid") == nil ||
		w.SetServices([]string{"web", "../api"}, "enable") == nil {
		t.Fatal("accepted invalid update")
	}
	if got, err := w.ServiceOverrides(); err != nil || len(got) != 0 {
		t.Fatalf("unexpected changes %v, %v", got, err)
	}
	for _, data := range []string{`{`, `null`, `{"api":null}`, `{"api":"false"}`, `{"../api":true}`} {
		path := filepath.Join(w.DataDir, ServicesFile)
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if err := w.SetServices([]string{"web"}, "enable"); err == nil {
			t.Fatalf("accepted corrupt file %s", data)
		}
		if got, err := os.ReadFile(path); err != nil || string(got) != data {
			t.Fatalf("changed corrupt file %q to %q, %v", data, got, err)
		}
	}
}

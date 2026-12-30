package workspace

import (
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/project/config"
)

func TestSaveSources(t *testing.T) {
	w := Workspace{Home: t.TempDir(), File: filepath.Join(t.TempDir(), "bothy.yaml")}
	const projects = "projects: {api: {}, web: {helm: {chart: ./chart}}}"
	if err := os.WriteFile(w.File, []byte(projects), 0600); err != nil {
		t.Fatal(err)
	}
	lock, err := w.Open("preview", "", true)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if err := w.SaveSources([]string{"api", "web"}, "published"); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"api": "published", "web": "published"}
	before, err := os.ReadFile(w.StatePath)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		names []string
		mode  string
		want  string
	}{
		{nil, "local", "at least one service"},
		{[]string{"api"}, "invalid", "invalid source mode"},
		{[]string{"api", "web"}, "local", "web: chart has no local build"},
		{[]string{"api", "missing"}, "default", "unknown service missing"},
	} {
		err := w.SaveSources(tc.names, tc.mode)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%s %v: %v", tc.mode, tc.names, err)
		}
		after, err := os.ReadFile(w.StatePath)
		if err != nil || !bytes.Equal(before, after) || !maps.Equal(w.State.Sources, want) {
			t.Fatalf("%s %v changed sources: %v, %s, %v", tc.mode, tc.names, w.State.Sources, after, err)
		}
	}
	if err := w.SaveSources([]string{"api"}, defaultChoice); err != nil {
		t.Fatal(err)
	}
	delete(want, "api")
	saved, err := readState(w.StatePath, w.Owner)
	if err != nil || saved.Environment != "preview" {
		t.Fatal(saved, err)
	}
	if !maps.Equal(saved.Sources, want) || !maps.Equal(w.State.Sources, want) {
		t.Fatal(saved.Sources, w.State.Sources)
	}
	w.StatePath = filepath.Join(w.DataDir, "missing", "state.json")
	err = w.SaveSources([]string{"web"}, defaultChoice)
	if !os.IsNotExist(err) || !maps.Equal(w.State.Sources, want) {
		t.Fatal("failed write changed source selection", w.State.Sources, err)
	}
}

func TestServiceSelections(t *testing.T) {
	w := Workspace{DataDir: t.TempDir(), File: filepath.Join(t.TempDir(), "bothy.yaml")}
	const projects = `profiles: {quick: [web, api]}
projects:
  web: {helm: {chart: ./site}}
  helper: {context: ./helper}
  api: {image: api, context: ./api}
  worker: {image: busybox}
`
	if err := os.WriteFile(w.File, []byte(projects), 0600); err != nil {
		t.Fatal(err)
	}
	w.State.Sources = map[string]string{"api": "local"}
	if err := w.SetServices([]string{"worker", "removed"}, "enable"); err != nil {
		t.Fatal(err)
	}
	opt := config.Options{Profile: "quick"}
	want := []ServiceSelection{
		{Name: "api", Owner: "bothy", Enabled: true, Default: true, Override: "default", Source: "local"},
		{Name: "helper", Owner: "bothy", Override: "default", Source: "none"},
		{Name: "web", Owner: "bothy", Enabled: true, Default: true, Override: "default", Source: "chart"},
		{Name: "worker", Owner: "bothy", Enabled: true, Override: "enabled", Source: "published"},
	}
	if rows, err := w.ServiceSelections(opt); err != nil || !slices.Equal(rows, want) {
		t.Fatalf("got %+v, want %+v, error %v", rows, want, err)
	}
	if err := w.SetServices([]string{"api", "web", "worker", "helper"}, "disable"); err != nil {
		t.Fatal(err)
	}
	rows, err := w.ServiceSelections(opt)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row.Enabled || row.Source != "none" || row.Override != "disabled" {
			t.Errorf("expected all projects disabled, got %+v", row)
		}
	}
	opt.Services = []string{"helper"}
	rows, err = w.ServiceSelections(opt)
	if err != nil {
		t.Fatal(err)
	}
	if row := rows[1]; row.Default || !row.Pinned || !row.Enabled || row.Override != "disabled" ||
		row.Source != "local" {
		t.Fatalf("unexpected pinned project: %+v", row)
	}
}

func TestSaveServiceSelections(t *testing.T) {
	w := Workspace{Home: t.TempDir(), File: filepath.Join(t.TempDir(), "bothy.yaml")}
	if err := os.WriteFile(
		w.File,
		[]byte("projects: {api: {}, web: {}, worker: {}, jobs: {deploy: false}}"),
		0600,
	); err != nil {
		t.Fatal(err)
	}
	launch, err := w.Open("dev", "", true)
	if err != nil {
		t.Fatal(err)
	}
	defer launch.Close()
	if err := w.SetServices([]string{"api", "removed"}, "enable"); err != nil {
		t.Fatal(err)
	}
	opt := config.Options{}
	before, err := w.ServiceSelections(opt)
	if err != nil {
		t.Fatal(err)
	}
	after := slices.Clone(before)
	after[0].Override = "default" // Clear an explicit enable even though api stays on.
	after[1].Override = "enabled"
	after[2].Override = "disabled"
	if err := w.SetServices([]string{"worker"}, "disable"); err != nil {
		t.Fatal(err)
	}
	if _, err := w.SaveServiceSelections(opt, before, after); err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"jobs": true, "web": false, "worker": false, "removed": true}
	if got, err := w.ServiceOverrides(); err != nil || !maps.Equal(got, want) {
		t.Fatalf("saved %v, want %v, error %v", got, want, err)
	}
}

func TestSaveServiceSelectionsRejected(t *testing.T) {
	for _, tc := range []struct {
		name     string
		pinned   []string
		external []string
		override string
		wantErr  string
	}{
		{"last project", nil, nil, "disabled", "at least one"},
		{"invalid", nil, nil, "invalid", "invalid service override"},
		{"pinned", []string{"web"}, nil, "disabled", "pinned"},
		{"concurrent edit", nil, []string{"web"}, "enabled", "changed"},
	} {
		w := Workspace{DataDir: t.TempDir(), File: filepath.Join(t.TempDir(), "bothy.yaml")}
		if err := os.WriteFile(w.File, []byte("projects: {web: {}, api: {}}"), 0600); err != nil {
			t.Fatal(err)
		}
		opt := config.Options{Services: tc.pinned}
		before, err := w.ServiceSelections(opt)
		if err != nil {
			t.Fatal(err)
		}
		after := slices.Clone(before)
		after[0].Override = "disabled"
		after[1].Override = tc.override
		if len(tc.external) != 0 {
			if err := w.SetServices(tc.external, "disable"); err != nil {
				t.Fatal(err)
			}
		}
		initial, err := w.ServiceOverrides()
		if err != nil {
			t.Fatal(err)
		}
		_, err = w.SaveServiceSelections(opt, before, after)
		if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
			t.Fatalf("%s: save error %v, want %q", tc.name, err, tc.wantErr)
		}
		if got, err := w.ServiceOverrides(); err != nil || !maps.Equal(got, initial) {
			t.Fatalf("%s: partial update: %v, want %v, error %v", tc.name, got, initial, err)
		}
	}
}

func TestSaveServiceSelectionsRevalidates(t *testing.T) {
	w := Workspace{DataDir: t.TempDir(), File: filepath.Join(t.TempDir(), "bothy.yaml")}
	const projects = `projects:
  api: {image: api}
  web: {helm: {chart: ./web}, deploy: false}
`
	if err := os.WriteFile(w.File, []byte(projects), 0600); err != nil {
		t.Fatal(err)
	}
	w.State.Sources = map[string]string{"web": "local"}
	opt := config.Options{}
	before, err := w.ServiceSelections(opt)
	if err != nil {
		t.Fatal(err)
	}
	after := slices.Clone(before)
	after[1].Override = "enabled"
	_, err = w.SaveServiceSelections(opt, before, after)
	if err == nil || !strings.Contains(err.Error(), "chart has no local build") {
		t.Fatalf("invalid source should prevent enabling web: %v", err)
	}
	local := filepath.Join(filepath.Dir(w.File), "bothy.local.yaml")
	if err = os.WriteFile(local, []byte("projects: {api: {deploy: false}}"), 0600); err != nil {
		t.Fatal(err)
	}
	after = slices.Clone(before)
	after[0].Override = "enabled"
	_, err = w.SaveServiceSelections(opt, before, after)
	if err == nil || !strings.Contains(err.Error(), "api changed") {
		t.Fatalf("expected changed defaults to prevent stale edit: %v", err)
	}
	if got, err := w.ServiceOverrides(); err != nil || len(got) != 0 {
		t.Fatalf("unexpected service changes %v, error %v", got, err)
	}
}

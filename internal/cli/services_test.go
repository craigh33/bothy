package cli

import (
	"bytes"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/config"
	"github.com/craigh33/bothy/internal/workspace"
)

func TestListServices(t *testing.T) {
	file := filepath.Join(t.TempDir(), "bothy.yaml")
	const projects = `profiles: {quick: [web, api]}
projects:
  web: {helm: {chart: ./site}}
  helper: {context: ./helper}
  api: {image: api, context: ./api}
  worker: {image: busybox}
`
	if err := os.WriteFile(file, []byte(projects), 0600); err != nil {
		t.Fatal(err)
	}
	opt := config.Options{
		File: file, Profile: "quick",
		Sources: map[string]string{"api": "local"},
		Enabled: map[string]bool{"worker": true, "removed": true},
	}
	want := []serviceSelection{
		{"api", true, "default", "local"},
		{"helper", false, "default", "none"},
		{"web", true, "default", "chart"},
		{"worker", true, "enabled", "published"},
	}
	cfg, err := config.Read(file, false)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err = listServices(&out, true, cfg, opt); err != nil {
		t.Fatal(err)
	}
	var got []serviceSelection
	if err = json.Unmarshal(out.Bytes(), &got); err != nil || !slices.Equal(got, want) {
		t.Fatalf("services: %v, want %v, error %v", got, want, err)
	}
	cfg, err = config.Read(file, false)
	if err != nil {
		t.Fatal(err)
	}
	out.Reset()
	opt.Enabled = map[string]bool{"web": false, "api": false}
	if err = listServices(&out, false, cfg, opt); err != nil {
		t.Fatal(err)
	}
	table := strings.Join(strings.Fields(out.String()), " ")
	if table != "SERVICE ENABLED OVERRIDE SOURCE api false disabled none helper false default none "+
		"web false disabled none worker false default none" {
		t.Fatal(table)
	}
}

func TestServices(t *testing.T) {
	w := workspace.Workspace{File: filepath.Join(t.TempDir(), "bothy.yaml"), DataDir: t.TempDir()}
	if err := os.WriteFile(w.File, []byte("projects: {api: {}, web: {}}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := w.SetServices([]string{"removed"}, "enable"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		action string
		args   []string
		valid  bool
		want   map[string]bool
	}{
		{actionEnable, []string{"api", "unknown"}, false, map[string]bool{"removed": true}},
		{actionDisable, []string{"removed"}, false, map[string]bool{"removed": true}},
		{actionServices, []string{"removed"}, true, nil},
		{actionEnable, []string{"web", "api"}, true, map[string]bool{"web": true, "api": true}},
		{actionServices, []string{"api", "unknown"}, false, map[string]bool{"web": true, "api": true}},
		{actionDisable, []string{"web"}, true, map[string]bool{"web": false, "api": true}},
		{actionServices, nil, true, nil},
	} {
		cmd := invocation{reset: tc.action == actionServices}
		err := cmd.services(tc.action, tc.args, &w)
		if (err == nil) != tc.valid || err != nil && !strings.Contains(err.Error(), "unknown service") {
			t.Fatalf("%s %v: %v", tc.action, tc.args, err)
		}
		if got, err := w.ServiceOverrides(); err != nil || !maps.Equal(got, tc.want) {
			t.Fatalf("%s %v: saved %v, want %v, error %v", tc.action, tc.args, got, tc.want, err)
		}
	}
}

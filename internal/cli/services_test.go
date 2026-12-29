package cli

import (
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/workspace"
)

func TestListServices(t *testing.T) {
	rows := []workspace.ServiceSelection{
		{Name: "api", Owner: "bothy", Enabled: true, Override: "default", Source: "local", Default: true, Pinned: true},
		{Name: "web", Owner: "bothy", Enabled: false, Override: "disabled", Source: "none"},
	}
	var out bytes.Buffer
	if err := listServices(&out, true, rows); err != nil {
		t.Fatal(err)
	}
	want := `[{"name":"api","owner":"bothy","enabled":true,"override":"default","source":"local"},` +
		`{"name":"web","owner":"bothy","enabled":false,"override":"disabled","source":"none"}]`
	if got := strings.TrimSpace(out.String()); got != want {
		t.Fatalf("services: %s, want %s", got, want)
	}
	out.Reset()
	if err := listServices(&out, false, rows); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(
		strings.Fields(out.String()),
		" ",
	); got != "SERVICE OWNER ENABLED OVERRIDE SOURCE api bothy true default local web bothy false disabled none" {
		t.Fatal(got)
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

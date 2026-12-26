package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/status"
	"github.com/craigh33/bothy/internal/store"
	"github.com/craigh33/bothy/internal/workspace"
	"github.com/craigh33/bothy/tests/mocks"
)

func TestInspect(t *testing.T) {
	w := savedWorkspace(t, t.TempDir(), "preview")
	got := Inspect(t.Context(), w, "web", Overview)
	if got.Err != nil || got.SelectionErr == nil || len(got.Rows) != 0 || got.Updated.IsZero() {
		t.Fatalf("missing config should only affect the service preview: %+v", got)
	}
	if err := os.WriteFile(w.File, []byte("name: shop\nprojects: {web: {}}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := w.SetServices([]string{"web"}, "disable"); err != nil {
		t.Fatal(err)
	}
	got = Inspect(t.Context(), w, "web", Logs)
	if got.Err != nil || got.SelectionErr != nil || len(got.Selections) != 1 || got.Selections[0].Enabled {
		t.Fatalf("stopped service preview: %+v", got)
	}
}

func TestInspectContext(t *testing.T) {
	w := savedWorkspace(t, t.TempDir(), "preview")
	w.State.Runtime, w.State.Cluster, w.State.ClusterID = "kubeconfig", "review", "old"
	w.State.Kubeconfig = filepath.Join(w.Home, "config")
	if err := store.Save(w.StatePath, w.State); err != nil {
		t.Fatal(err)
	}
	before := os.Getenv("KUBECONFIG")
	w.Commands = &mocks.MockRunner{OutputFunc: func(cmd *exec.Cmd) (string, error) {
		if !slices.Contains(cmd.Env, "KUBECONFIG="+w.State.Kubeconfig) ||
			!strings.HasSuffix(strings.Join(cmd.Args, " "), "--context review") {
			t.Fatal("missing explicit target", cmd.Args)
		}
		return `{"current-context":"review","clusters":[{"name":"new","cluster":{"server":"https://new"}}]}`, nil
	}}
	got := Inspect(t.Context(), w, "", Warnings)
	if got.Err == nil || !strings.Contains(got.Err.Error(), "another cluster") || os.Getenv("KUBECONFIG") != before {
		t.Fatal(got.Err)
	}
}

func TestGrafanaEndpoints(t *testing.T) {
	var w workspace.Workspace
	rows := []status.Service{{Name: "lgtm", Source: "published"}}
	if got := grafanaEndpoints(&w, rows, "web"); got != nil {
		t.Fatal("treated a project as the monitoring add-on")
	}
	w.State.Phase = "watching"
	w.State.Ports = map[string]workspace.Binding{
		"lgtm:3000": {Local: 9000}, "lgtm:4317": {Local: 9001}, "lgtm:4318": {Local: 9002},
	}
	rows[0].Source = "add-on"
	got := grafanaEndpoints(&w, rows, "web")
	if got == nil || got.URL != "http://127.0.0.1:9000/d/bothy-services/bothy-services?var-service=web" ||
		got.OTLPGRPC != "http://127.0.0.1:9001" || got.OTLPHTTP != "http://127.0.0.1:9002" {
		t.Fatal(got)
	}
	w.State.Phase = "running"
	if got = grafanaEndpoints(&w, rows, "web"); !got.Offline || got.URL != "" {
		t.Fatal("advertised an unowned dashboard port", got)
	}
}

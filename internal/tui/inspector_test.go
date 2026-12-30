package tui

import (
	"os"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/workspace"
	"github.com/craigh33/bothy/internal/workspace/status"

	"github.com/craigh33/bothy/internal/host/store"
)

func TestInspect(t *testing.T) {
	d := switchDashboard(t)
	w := d.w
	state := w.State
	state.Phase = stoppedPhase
	if err := store.Save(w.StatePath, state); err != nil {
		t.Fatal(err)
	}
	got := inspect(t.Context(), w, "", overview)
	if got.err != nil || got.state.Phase != stoppedPhase || got.serviceSummary != "Disabled (2)   api, worker" {
		t.Fatal(got)
	}
	state.Namespace = "bothy-other"
	if err := store.Save(w.StatePath, state); err != nil {
		t.Fatal(err)
	}
	if got = inspect(t.Context(), w, "", overview); got.err == nil || len(got.rows) != 0 {
		t.Fatal(got)
	}
}

func TestInspectExternal(t *testing.T) {
	d := switchDashboard(t)
	const spec = `name: shop
profiles: {quick: [web]}
projects: {web: {image: nginx}}
external:
  payments: {owner: linked, context: team-dev, namespace: billing, deployment: payments}
  shipping: {owner: skaffold, context: team-dev, namespace: shipping, deployment: shipping}
`
	if err := os.WriteFile(d.w.File, []byte(spec), 0600); err != nil {
		t.Fatal(err)
	}
	state := d.w.State
	state.Phase = stoppedPhase
	if err := store.Save(d.w.StatePath, state); err != nil {
		t.Fatal(err)
	}
	s := inspect(t.Context(), d.w, "", overview)
	if s.serviceSummary != "Read-only   payments (linked), shipping (skaffold)" || len(s.rows) != 0 {
		t.Fatal(s)
	}
	d.openServices()
	if d.editor == nil || len(d.editor.Rows) != 1 || d.editor.Rows[0].Name != "web" {
		t.Fatal("external workload appeared in switch controls")
	}
}

func TestOverviewEndpoints(t *testing.T) {
	state := workspace.State{Phase: watchingPhase, Ports: map[string]workspace.Binding{"web:80": {Local: 18080}}}
	row := status.Service{Name: "web", Status: "PortOffline", Context: "kind-local", Namespace: "bothy-first"}
	text := strings.Join(overviewLines(state, "first", row), " ")
	if strings.Contains(text, "18080") || strings.Contains(text, "--repair") || !strings.Contains(text, "reconnect") {
		t.Fatal(text)
	}
	row.Status = "Ready"
	row.AgentLaunch = true
	row.ProxyHost = "web.shop.first.localhost"
	row.Endpoints = map[string]string{"web:80": "http://127.0.0.1:19090"}
	text = strings.Join(overviewLines(state, "first", row), " ")
	for _, want := range []string{"Started in agent mode", "19090", row.Context, row.Namespace, row.ProxyHost} {
		if !strings.Contains(text, want) {
			t.Errorf("%s missing in %s", want, text)
		}
	}
}

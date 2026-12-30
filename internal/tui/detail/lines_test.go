package detail

import (
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/workspace"
	"github.com/craigh33/bothy/internal/workspace/status"

	"github.com/craigh33/bothy/internal/app"
)

func TestOverviewEndpoints(t *testing.T) {
	state := workspace.State{Phase: "watching", Ports: map[string]workspace.Binding{"web:80": {Local: 18080}}}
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

func TestLines(t *testing.T) {
	data := app.Snapshot{Events: []string{"node unavailable"}}
	if got := Lines(data, app.Warnings); len(got) != 1 || got[0] != data.Events[0] {
		t.Fatalf("workspace warnings without a selected service: %v", got)
	}
	if got := Lines(data, app.Overview); len(got) != 0 {
		t.Fatalf("expected an empty overview, got %v", got)
	}
}

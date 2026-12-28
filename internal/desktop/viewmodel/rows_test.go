package viewmodel

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/status"
	"github.com/craigh33/bothy/internal/workspace"
)

func TestRows(t *testing.T) {
	m, w, q := testModel(t)
	m.Open(w)
	q.next(t)()
	m.Toggle(0)
	s := m.Snapshot
	s.Rows = []status.Service{
		{Name: "api", Status: "Ready", Source: "local", Ready: 1, Desired: 1, Ports: []string{"9000", "9001"}},
		{Name: "db", Status: "Starting", Source: "add-on", Desired: 1},
	}
	got := Rows(m.Selection, s)
	want := []Row{
		{Name: "api", State: "Ready", Source: "local", Ready: "1/1", Ports: "9000, 9001", Selection: 0, Edited: true},
		{Name: "web", State: "Not running", Source: "published", Selection: 1, Enabled: true},
		{Name: "db", State: "Starting", Source: "add-on", Ready: "0/1", Selection: -1},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("rows %+v, want %+v", got, want)
	}
	s.Err = errors.New("stale")
	for _, r := range Rows(m.Selection, s) {
		if r.State != "Unknown" || r.Ready != "" || r.Ports != "" {
			t.Fatal("stale health shown as current", r)
		}
	}
	if got = Rows(m.Selection, m.Snapshot); got[0].State != "Disabled" {
		t.Fatal("disabled project without deployment", got)
	}
}

func TestRowsReadOnly(t *testing.T) {
	if got := Rows(nil, app.Snapshot{}); len(got) != 0 {
		t.Fatal(got)
	}
	s := app.Snapshot{
		Selections: []workspace.ServiceSelection{{Name: "api", Enabled: true, Pinned: true}},
		Rows:       []status.Service{{Name: "api", Status: "Ready"}},
	}
	got := Rows(nil, s)
	if len(got) != 1 || got[0].Selection != -1 || !got[0].Pinned || got[0].State != "Ready" {
		t.Fatal(got)
	}
}

func TestOverview(t *testing.T) {
	s := app.Snapshot{
		State: workspace.State{
			Ports: map[string]workspace.Binding{
				"web:8080": {Local: 18080}, "web:9090": {Local: 19090},
				"web-dev:8080": {Local: 25000}, "web:80": {},
			},
			HTTP: map[string]int{"web": 8080}, Sources: map[string]string{"web": "local"},
		},
		Selections: []workspace.ServiceSelection{{Name: "web", Override: "disabled"}},
		Rows: []status.Service{{
			Name: "web", Status: "Ready", Ready: 2, Desired: 2, Source: "published",
			Pods: []status.Pod{{Name: "web-1", Phase: "Running", Node: "node-a"}},
		}},
	}
	got := strings.Join(Details(s, "web", app.Overview, ""), "\n")
	for _, want := range []string{
		"2/2 ready", "Live source    published", "web-1    Running    node-a",
		"Saved selection    Disabled (workspace override)", "Next source    local",
		"web:8080    →    http://127.0.0.1:18080\nweb:9090    →    127.0.0.1:19090",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}
	if strings.Contains(got, "25000") || strings.Contains(got, "127.0.0.1:0") {
		t.Fatal("included unrelated addresses", got)
	}
	s.Selections[0].Pinned = true
	s.Selections[0].Enabled = true
	got = strings.Join(Details(s, "web", app.Overview, ""), "\n")
	if !strings.Contains(got, "Enabled by name") || !strings.Contains(got, "Disabled (workspace override)") {
		t.Fatal("dev target obscured saved preference", got)
	}
}

func TestDetails(t *testing.T) {
	s := app.Snapshot{
		Logs: []string{"api", "Web"}, Events: []string{"scheduled"},
		Grafana: &app.GrafanaEndpoints{URL: "http://127.0.0.1:3000", OTLPGRPC: "http://127.0.0.1:4317"},
		Rows:    []status.Service{{Name: "web", Usage: &status.Usage{CPU: 7, Memory: 2 << 20}}, {Name: "api"}},
	}
	for _, tc := range []struct {
		view         app.View
		filter, want string
	}{
		{app.Logs, "WEB", "Web"}, {app.Previous, "other", ""},
		{app.Events, "", "scheduled"}, {app.Warnings, "SCH", "scheduled"},
		{app.Metrics, "", "web 7.0 mCPU 2.0 MiB"}, {app.Grafana, "", "http://127.0.0.1:3000 OTLP gRPC http://127.0.0.1:4317"},
	} {
		lines := Details(s, "web", tc.view, tc.filter)
		if got := strings.Join(strings.Fields(strings.Join(lines, " ")), " "); got != tc.want {
			t.Errorf("view %d, got %q, want %q", tc.view, got, tc.want)
		}
	}
	s.Selected = -1
	for _, view := range []app.View{app.Logs, app.Previous, app.Events, app.Grafana} {
		if lines := Details(s, "absent", view, ""); len(lines) > 0 {
			t.Errorf("leaked service data for view %d", view)
		}
	}
	if got := Details(s, "absent", app.Warnings, ""); !slices.Equal(got, s.Events) {
		t.Fatal("workspace warnings hidden by disabled selection")
	}
}

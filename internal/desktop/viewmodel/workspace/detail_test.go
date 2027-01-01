package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/app/sharing"
	"github.com/craigh33/bothy/internal/desktop/i18n"
	"github.com/craigh33/bothy/internal/workspace"
	"github.com/craigh33/bothy/internal/workspace/status"
)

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
			Endpoints:   map[string]string{"web:8080": "http://127.0.0.1:18080", "web:9090": "127.0.0.1:19090"},
			AgentLaunch: true, Context: "kind-shop", Namespace: "bothy-team", ProxyHost: "web.shop.team.localhost",
			Pods: []status.Pod{{Name: "web-1", Phase: "Running", Node: "node-a"}},
		}},
	}
	got := strings.Join(Details(s, "web", app.Overview, ""), "\n")
	for _, want := range []string{
		"Started in agent mode", "kind-shop", "bothy-team", "web.shop.team.localhost", "2/2 ready", "Live source    published", "web-1    Running    node-a",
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

func TestDetailsReadFailure(t *testing.T) {
	s := app.Snapshot{
		Err:  errors.New("cluster offline"),
		Rows: []status.Service{{Name: "api", Usage: &status.Usage{CPU: 2}}},
	}
	for _, view := range []app.View{app.Warnings, app.Metrics, app.Previous, app.Events, app.Logs, app.Grafana} {
		lines := Details(s, "api", view, "filter")
		if !slices.Equal(lines, []string{s.Err.Error()}) {
			t.Errorf("view %d hid failure: %q", view, lines)
		}
	}
}

func TestDetailsFilteredError(t *testing.T) {
	s := app.Snapshot{Logs: []string{"Ready", "api"}, DetailErr: errors.New("disconnected")}
	got := Details(s, "api", app.Logs, "none")
	if !slices.Equal(got, []string{"disconnected"}) {
		t.Fatal("filter hid read error", got)
	}
}

func TestDetailsLanguage(t *testing.T) {
	i18n.SetLanguage("de")
	t.Cleanup(func() { i18n.SetLanguage("en-GB") })
	s := app.Snapshot{
		Logs: []string{"Ready", "api"},
		Rows: []status.Service{{Name: "Ready", Status: "Ready", Ready: 1, Desired: 1, Restarts: 1}},
	}
	if got := Details(s, "Ready", app.Logs, ""); !slices.Equal(got, s.Logs) {
		t.Fatal("translated logs", got)
	}
	if got := Details(
		s,
		"Ready",
		app.Overview,
		"",
	); len(got) != 1 ||
		got[0] != "Ready    Bereit    1/1 bereit    1 Neustart" {
		t.Fatal(got)
	}
}

func TestCanOpenPreview(t *testing.T) {
	file := filepath.Join(t.TempDir(), "bothy.yaml")
	data := "projects: {api: {image: nginx, preview: {url: https://team.invalid/api, audience: team, expiresAt: '2028-01-01T00:00:00Z'}}}"
	if err := os.WriteFile(file, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	before := time.Date(2027, 12, 31, 23, 59, 59, 0, time.UTC)
	p, err := sharing.Read(file, "api")
	if err != nil {
		t.Fatal(err)
	}
	m := Workspace{Current: workspace.Workspace{File: file}, Selected: "api"}
	m.Snapshot = app.Snapshot{Updated: before, Selections: []workspace.ServiceSelection{{Name: "api", Preview: p}}}
	lines := Details(m.Snapshot, "api", app.Overview, "")
	if !slices.Contains(lines, p.URL) || !m.CanOpenPreview("api", file, p, before) {
		t.Fatal(lines)
	}
	if m.CanOpenPreview("api", file, p, before.Add(time.Second)) || m.CanOpenPreview("other", file, p, before) {
		t.Fatal("stale link accepted")
	}
	for _, value := range []string{strings.Replace(data, "audience: team", "audience: everyone", 1), "projects: {api: {image: nginx}}"} {
		if err := os.WriteFile(file, []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
		if m.CanOpenPreview("api", file, p, before) {
			t.Fatal("changed link accepted")
		}
	}
}

func TestDescribe(t *testing.T) {
	const image = "registry.example.com/team/service@sha256:deadbeef"
	s := app.Snapshot{
		Selections: []workspace.ServiceSelection{{Name: "web", Image: image}},
		Rows: []status.Service{
			{Name: "api"},
			{
				Name:      "web",
				Status:    "Ready",
				Ready:     1,
				Desired:   1,
				Context:   "kind-shop",
				Namespace: "team",
				Pods:      []status.Pod{{Name: "web-1", Phase: "Running"}},
			},
		},
	}
	m := Workspace{Snapshot: s, Selected: "web"}
	info := m.Describe()
	if info.Image != image || info.Ready != "1/1" || !slices.Contains(info.Metadata, Field{"Phase", "Running"}) ||
		!slices.Contains(info.Metadata, Field{"Namespace", "team"}) {
		t.Fatal(info)
	}
	m.Snapshot.Err = errors.New("stale")
	info = m.Describe()
	if info.Ready != "" || info.Image != image || len(info.Metadata) > 0 {
		t.Fatal(info)
	}
}

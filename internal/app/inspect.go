package app

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/host/command"
	"github.com/craigh33/bothy/internal/project/config"
	"github.com/craigh33/bothy/internal/workspace"
	"github.com/craigh33/bothy/internal/workspace/status"
)

// View selects additional data to fetch alongside service health.
type View int

const events = "events"

const (
	Overview View = iota
	Logs
	Events
	Metrics
	Grafana
	Previous
	Warnings
)

// Snapshot reports one workspace at a point in time. Selected indexes Rows
// when nonempty. A detail or selection error leaves service health available.
type Snapshot struct {
	State      workspace.State
	Rows       []status.Service
	Selected   int
	Selections []workspace.ServiceSelection
	External   []workspace.ServiceSelection
	Logs       []string
	Events     []string
	Grafana    *GrafanaEndpoints
	Updated    time.Time

	Err, SelectionErr, DetailErr, UsageErr error
}

// ExternalOwner identifies read-only services without opening a team attachment.
func (s *Snapshot) ExternalOwner(name string) config.ServiceOwner {
	for _, row := range s.External {
		if row.Name == name {
			return row.Owner
		}
	}
	return ""
}

func (s *Snapshot) inventory(w *workspace.Workspace) {
	rows, err := w.ServiceInventory(serviceOptions(*w))
	s.SelectionErr = err
	for _, row := range rows {
		if row.Owner == config.OwnerBothy {
			s.Selections = append(s.Selections, row)
		} else {
			s.External = append(s.External, row)
		}
	}
}

// GrafanaEndpoints reports the selected dashboard and exposed telemetry receivers.
type GrafanaEndpoints struct {
	URL, OTLPHTTP, OTLPGRPC string
	Offline                 bool
}

// Inspect reads the service or workspace pane requested by a client.
func Inspect(ctx context.Context, w workspace.Workspace, selected string, view View) Snapshot {
	return Inspection{Selected: selected, View: view}.Read(ctx, w)
}

// Inspection can request resource samples alongside the selected pane.
type Inspection struct {
	Selected  string
	View      View
	WithUsage bool
}

// Read uses one verified workspace for health, details and optional charts.
func (q Inspection) Read(ctx context.Context, w workspace.Workspace) Snapshot {
	selected, view := q.Selected, q.View
	w, err := Open(w)
	if err != nil {
		return Snapshot{Err: err}
	}
	s := Snapshot{State: w.State, Updated: time.Now()}
	s.inventory(&w)
	if w.State.Namespace == "" || w.State.Phase == workspace.Stopped && view != Warnings {
		return s
	}
	if w.Commands == nil {
		w.Commands = command.Executor{}
	}
	if w.Backend == cluster.Existing {
		if s.Err = w.CheckContext(ctx); s.Err != nil {
			return s
		}
	}
	if w.State.Phase != workspace.Stopped {
		s.Rows, s.Err = status.Services(ctx, &w)
		if s.Err != nil {
			return s
		}
	}
	if len(s.Rows) == 0 && view != Warnings || s.ExternalOwner(selected) != "" && view != Warnings && view != Metrics {
		return s
	}
	var row status.Service
	if len(s.Rows) > 0 {
		s.Selected = max(0, slices.IndexFunc(s.Rows, func(row status.Service) bool { return row.Name == selected }))
		row = s.Rows[s.Selected]
	}
	if w.State.Compose != nil {
		return s
	}
	switch view {
	case Overview:
	case Logs, Previous:
		s.Logs, s.DetailErr = logLines(ctx, &w, row, view == Previous)
	case Events, Warnings:
		s.Events, s.DetailErr = eventLines(ctx, &w, row, view == Warnings)
	case Metrics:
		s.DetailErr = status.Measure(ctx, &w, s.Rows)
	case Grafana:
		s.Grafana = grafanaEndpoints(&w, s.Rows, row.Name)
	}
	if q.WithUsage && view != Metrics && len(s.Rows) > 0 {
		// A cluster without a metrics provider must still deliver its logs.
		const budget = 1500 * time.Millisecond
		metrics, cancel := context.WithTimeout(ctx, budget)
		defer cancel()
		s.UsageErr = status.Measure(metrics, &w, s.Rows)
	}
	return s
}

func grafanaEndpoints(w *workspace.Workspace, rows []status.Service, name string) *GrafanaEndpoints {
	if !slices.ContainsFunc(rows, func(r status.Service) bool { return r.Name == "lgtm" && r.Source == "add-on" }) {
		return nil
	}
	var endpoints GrafanaEndpoints
	const dashboard = "lgtm:3000"
	if b, ok := w.State.Ports[dashboard]; ok {
		endpoints.Offline = !w.Owns(dashboard, b)
		if !endpoints.Offline {
			endpoints.URL = fmt.Sprintf("http://127.0.0.1:%d/d/bothy-services/bothy-services?var-service=%s",
				b.Local, url.QueryEscape(name))
		}
	}
	if b, ok := w.State.Ports["lgtm:4318"]; ok && w.Owns("lgtm:4318", b) {
		endpoints.OTLPHTTP = fmt.Sprintf("http://127.0.0.1:%d", b.Local)
	}
	if b, ok := w.State.Ports["lgtm:4317"]; ok && w.Owns("lgtm:4317", b) {
		endpoints.OTLPGRPC = fmt.Sprintf("http://127.0.0.1:%d", b.Local)
	}
	return &endpoints
}

func logLines(ctx context.Context, w *workspace.Workspace, row status.Service, prior bool) ([]string, error) {
	if prior && row.Restarts == 0 {
		return nil, nil
	}
	args := []string{
		"logs",
		"deployment/" + row.Deployment,
		"--timestamps",
		"--tail=200",
		"--limit-bytes=65536",
		"--pod-running-timeout=2s",
	}
	if prior {
		args = append(args, "--previous")
	}
	data, err := status.Observe(ctx, w, args...)
	if err != nil || len(data) == 0 {
		return nil, err
	}
	return strings.Split(strings.TrimSuffix(string(data), "\n"), "\n"), nil
}

func eventLines(ctx context.Context, w *workspace.Workspace, row status.Service, warningsOnly bool) ([]string, error) {
	args := []string{"get", events, "-o", "json"}
	if warningsOnly {
		args = append(args, "--field-selector=type=Warning")
	}
	data, err := status.Observe(ctx, w, args...)
	if err != nil {
		return nil, err
	}
	return row.Events(data, warningsOnly)
}

// Preview returns the declared link for a single managed service in this snapshot.
func (s *Snapshot) Preview(project string) config.Preview {
	if s.SelectionErr == nil {
		for _, item := range s.Selections {
			if item.Name == project {
				return item.Preview
			}
		}
	}
	return config.Preview{}
}

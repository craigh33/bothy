package tui

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/workspace"
	"github.com/craigh33/bothy/internal/workspace/status"
)

type pane app.View

const (
	overview = pane(app.Overview)
	logs     = pane(app.Logs)
	events   = pane(app.Events)
	metrics  = pane(app.Metrics)
	grafana  = pane(app.Grafana)
	previous = pane(app.Previous)
	warnings = pane(app.Warnings)
)

const (
	readyStatus   = "Ready"
	addonSource   = "add-on"
	runningPhase  = "running"
	watchingPhase = "watching"
	stoppedPhase  = "stopped"
)

func (p pane) String() string {
	return [...]string{"Overview", "Logs", "Events", "Metrics", "Grafana", "Previous logs", "Workspace warnings"}[p]
}

type snapshot struct {
	state          workspace.State
	serviceSummary string
	rows           []status.Service
	index          int
	lines          []string
	err            error
	detailErr      error
	updated        time.Time
}

func inspect(ctx context.Context, w workspace.Workspace, selected string, view pane) snapshot {
	data := app.Inspect(ctx, w, selected, app.View(view))
	s := snapshot{
		state: data.State, rows: data.Rows, index: data.Selected,
		serviceSummary: serviceSummary(data),
		err:            data.Err, detailErr: data.DetailErr, updated: data.Updated,
	}
	if len(s.rows) == 0 && view != warnings {
		return s
	}
	owner := strings.TrimPrefix(s.state.Namespace, "bothy-")
	switch view {
	case overview:
		s.lines = overviewLines(s.state, owner, s.rows[s.index])
		for _, ref := range data.Selections {
			if ref.Name == s.rows[s.index].Name && ref.Image != "" {
				s.lines = append(s.lines, "Configured image: "+ref.Image)
			}
		}
		preview := data.Preview(s.rows[s.index].Name)
		s.lines = append(s.lines, app.PreviewLines(preview, s.updated, fmt.Sprintf)...)
		if app.PreviewActionsFor(preview, s.updated).Open {
			s.lines = append(s.lines, "o  Open team preview")
		}
	case logs, previous:
		s.lines = data.Logs
		if view == previous && s.rows[s.index].Restarts == 0 {
			s.lines = []string{"No restarts in the current pods."}
		}
	case events, warnings:
		s.lines = data.Events
	case grafana:
		s.lines = grafanaLines(owner, data.Grafana)
	case metrics:
		return s
	}
	return s
}

func overviewLines(state workspace.State, owner string, row status.Service) []string {
	var lines []string
	lines = append(
		lines,
		fmt.Sprintf("%s   %s   %d/%d ready   %d restarts", row.Name, row.Status, row.Ready, row.Desired, row.Restarts),
	)
	if next := state.Sources[row.Name]; next != "" {
		lines = append(lines, "Next launch: "+next)
	}
	if row.AgentLaunch {
		lines = append(lines, "Started in agent mode")
	}
	if row.Context != "" {
		lines = append(lines, row.Context+"  ·  "+row.Namespace)
	}
	for _, key := range slices.Sorted(maps.Keys(row.Endpoints)) {
		lines = append(lines, key+"  →  "+row.Endpoints[key])
	}
	if row.ProxyHost != "" {
		lines = append(lines, "Proxy host  "+row.ProxyHost)
	}
	if row.Status == "PortOffline" {
		if state.Phase == watchingPhase {
			lines = append(lines, "Waiting for dev to reconnect.")
		} else {
			lines = append(lines, "Repair with bothy ports --repair -w "+owner)
		}
	}
	if row.Status != readyStatus && row.Status != "PortOffline" {
		lines = append(lines, "Press e for scheduling and startup events, v for previous logs.")
	}
	for _, p := range row.Pods {
		lines = append(lines, fmt.Sprintf("%s   %s   %s", p.Name, p.Phase, p.Node))
	}
	return lines
}

func grafanaLines(owner string, endpoints *app.GrafanaEndpoints) []string {
	if endpoints == nil {
		return []string{
			"Add lgtm to addons in bothy.yaml and run bothy up.",
			"Use connect: [lgtm] on instrumented apps to set their OTLP endpoint.",
		}
	}
	var lines []string
	switch {
	case endpoints.Offline:
		lines = append(lines, "Grafana offline. Run bothy ports --repair -w "+owner)
	case endpoints.URL == "":
		lines = append(lines, "Enable a host forward for lgtm port 3000 in bothy.yaml.")
	default:
		lines = append(lines, endpoints.URL)
	}
	lines = append(lines, "", "From a container: http://lgtm:4318  (OTLP/HTTP)")
	if endpoints.OTLPHTTP != "" {
		lines = append(lines, "From the host:    "+endpoints.OTLPHTTP+"  (OTLP/HTTP)")
	}
	if endpoints.OTLPGRPC != "" {
		lines = append(lines, "From the host:    "+endpoints.OTLPGRPC+"  (OTLP/gRPC)")
	}
	return append(lines, "", "Alloy collects pod logs. Metrics and traces need an instrumented app.")
}

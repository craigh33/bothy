package detail

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/app/sharing"
	"github.com/craigh33/bothy/internal/workspace"
	"github.com/craigh33/bothy/internal/workspace/status"
)

func Summary(data app.Snapshot) string {
	if data.SelectionErr != nil {
		return "Service settings unavailable · t details"
	}
	var external, disabled, groups []string
	for _, row := range data.External {
		external = append(external, row.Name+" ("+string(row.Owner)+")")
	}
	if len(external) > 0 {
		groups = append(groups, "Read-only   "+strings.Join(external, ", "))
	}
	for _, row := range data.Selections {
		if !row.Enabled {
			disabled = append(disabled, row.Name)
		}
	}
	if len(disabled) > 0 {
		groups = append(groups, fmt.Sprintf("Disabled (%d)   %s", len(disabled), strings.Join(disabled, ", ")))
	}
	return strings.Join(groups, "   ·   ")
}

// Lines formats the selected pane without fetching data or mutating the dashboard.
func Lines(data app.Snapshot, view app.View) []string {
	if view != app.Warnings && len(data.Rows) == 0 {
		return nil
	}
	owner := strings.TrimPrefix(data.State.Namespace, "bothy-")
	switch view {
	case app.Overview:
		row := data.Rows[data.Selected]
		lines := overviewLines(data.State, owner, row)
		for _, ref := range data.Selections {
			if ref.Name == row.Name && ref.Image != "" {
				lines = append(lines, "Configured image: "+ref.Image)
			}
		}
		preview := data.Preview(row.Name)
		lines = append(lines, sharing.Lines(preview, data.Updated, fmt.Sprintf)...)
		if sharing.ActionsFor(preview, data.Updated).Open {
			lines = append(lines, "o  Open team preview")
		}
		return lines
	case app.Logs, app.Previous:
		if view == app.Previous && data.Rows[data.Selected].Restarts == 0 {
			return []string{"No restarts in the current pods."}
		}
		return data.Logs
	case app.Events, app.Warnings:
		return data.Events
	case app.Grafana:
		return grafanaLines(owner, data.Grafana)
	case app.Metrics:
		return nil
	}
	return nil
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
		if state.Phase == "watching" {
			lines = append(lines, "Waiting for dev to reconnect.")
		} else {
			lines = append(lines, "Repair with bothy ports --repair -w "+owner)
		}
	}
	if row.Status != "Ready" && row.Status != "PortOffline" {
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

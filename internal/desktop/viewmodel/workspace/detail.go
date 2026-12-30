package workspace

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/app/sharing"
	"github.com/craigh33/bothy/internal/desktop/i18n"
	"github.com/craigh33/bothy/internal/project/config"
	"github.com/craigh33/bothy/internal/workspace/status"
)

// Details returns the current pane as searchable, copyable lines.
func Details(s app.Snapshot, selected string, view app.View, filter string) []string {
	if s.Err != nil && view != app.Overview {
		return []string{s.Err.Error()}
	}
	if serviceDetails(view) && s.Selected < 0 {
		return nil
	}
	var lines []string
	switch view {
	case app.Logs, app.Previous:
		lines = s.Logs
	case app.Events, app.Warnings:
		lines = s.Events
	case app.Grafana:
		lines = grafanaLines(s.Grafana)
	case app.Metrics:
		const bytesPerMiB = 1 << 20
		for _, r := range s.Rows {
			if u := r.Usage; u != nil {
				mib := float64(u.Memory) / bytesPerMiB
				lines = append(lines, i18n.T("%-24s %7.1f mCPU    %8.1f MiB", r.Name, u.CPU, mib))
			}
		}
	case app.Overview:
		lines = overview(s, selected)
	}
	if filter != "" {
		filter = strings.ToLower(filter)
		var result []string
		for _, line := range lines {
			if strings.Contains(strings.ToLower(line), filter) {
				result = append(result, line)
			}
		}
		lines = result
	}
	if s.DetailErr != nil {
		lines = append(slices.Clip(lines), s.DetailErr.Error())
	}
	return lines
}

func overview(s app.Snapshot, name string) []string {
	switch owner := s.ExternalOwner(name); {
	case name == "":
		return nil
	case owner != "":
		return []string{strings.Join([]string{name, i18n.T(string(owner)), i18n.T("Read-only")}, "    ")}
	}
	var lines []string
	i := slices.IndexFunc(s.Rows, func(r status.Service) bool { return r.Name == name })
	switch {
	case s.Err != nil:
		lines = append(lines, name+"    "+i18n.T("Live state unavailable"))
	case i < 0:
		lines = append(lines, name+"    "+i18n.T("Not running"))
	default:
		r := s.Rows[i]
		lines = append(
			lines,
			strings.Join(
				[]string{
					name,
					i18n.T(r.Status),
					i18n.T("%d/%d ready", r.Ready, r.Desired),
					i18n.N("%d restart", "%d restarts", r.Restarts),
				},
				"    ",
			),
		)
		if r.Source != "" {
			lines = append(lines, i18n.T("Live source")+"    "+i18n.T(r.Source))
		}
		for _, pod := range r.Pods {
			lines = append(lines, fmt.Sprintf("%s    %s    %s", pod.Name, pod.Phase, pod.Node))
		}
		lines = append(lines, serviceNotes(s, r)...)
		if r.Context != "" {
			lines = append(lines, r.Context+"    ·    "+r.Namespace)
		}
		for _, key := range slices.Sorted(maps.Keys(r.Endpoints)) {
			lines = append(lines, key+"    →    "+r.Endpoints[key])
		}
		if r.ProxyHost != "" {
			lines = append(lines, i18n.T("Proxy host")+"    "+r.ProxyHost)
		}
	}
	lines = append(lines, savedSettings(s, name)...)
	lines = append(lines, sharing.Lines(s.Preview(name), s.Updated, i18n.T)...)
	return lines
}

func serviceNotes(s app.Snapshot, r status.Service) []string {
	var lines []string
	if r.Status == "PortOffline" {
		if s.State.Phase == "watching" {
			lines = append(lines, i18n.T("Waiting for dev to reconnect."))
		} else {
			lines = append(lines, i18n.T("Port forward offline. Use Repair port forwards in Tools."))
		}
	}
	if r.AgentLaunch {
		lines = append(lines, i18n.T("Started in agent mode"))
	}
	return lines
}

func savedSettings(s app.Snapshot, name string) []string {
	var lines []string
	source := s.State.Sources[name]
	for _, c := range s.Selections {
		if c.Name != name {
			continue
		}
		enabled := c.Enabled
		from := i18n.T("project default")
		if s.State.Profile != "" {
			from = i18n.T("profile %s", s.State.Profile)
		}
		if c.Preset {
			from = i18n.T("imported default")
		}
		if c.Pinned {
			lines = append(lines, i18n.T("Dev session    Enabled by name"))
			enabled = c.Default
		}
		if c.Override == "enabled" || c.Override == "disabled" {
			from, enabled = i18n.T("workspace override"), c.Override == "enabled"
		}
		choice := "Disabled"
		if enabled {
			choice = "Enabled"
			source = cmp.Or(source, c.Source)
		}
		lines = append(lines, i18n.T("Saved selection    %s (%s)", i18n.T(choice), from))
		if c.Image != "" {
			lines = append(lines, i18n.T("Configured image")+"    "+c.Image)
		}
		break
	}
	if source != "" && source != "none" {
		lines = append(lines, i18n.T("Next source")+"    "+i18n.T(source))
	}
	return lines
}

func grafanaLines(g *app.GrafanaEndpoints) []string {
	if g == nil {
		return []string{i18n.T("Connect the lgtm add-on to enable Grafana.")}
	}
	var lines []string
	switch {
	case g.Offline:
		lines = append(lines, i18n.T("Grafana is offline. Use Repair port forwards in Tools."))
	case g.URL == "":
		lines = append(lines, i18n.T("Enable a host forward for lgtm port 3000."))
	default:
		lines = append(lines, g.URL)
	}
	if g.OTLPHTTP != "" {
		lines = append(lines, "OTLP HTTP    "+g.OTLPHTTP)
	}
	if g.OTLPGRPC != "" {
		lines = append(lines, "OTLP gRPC    "+g.OTLPGRPC)
	}
	return lines
}

// CanOpenPreview verifies the exact project and link the user confirmed.
func (m *Workspace) CanOpenPreview(project, file string, reviewed config.Preview, now time.Time) bool {
	return m.Current.File == file && m.Selected == project && sharing.Unchanged(file, project, reviewed, now)
}

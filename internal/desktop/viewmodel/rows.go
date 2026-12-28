package viewmodel

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/status"
)

// Row keeps the requested project state separate from the observed deployment.
type Row struct {
	Name, Source, State, Ready, Ports string
	Selection                         int
	Enabled, Edited, Pinned           bool
}

// Rows includes disabled projects as well as deployments managed by add-ons.
func Rows(selection *app.Selection, snapshot app.Snapshot) []Row {
	choices := snapshot.Selections
	if selection != nil {
		choices = selection.Rows
	}
	live := make(map[string]status.Service, len(snapshot.Rows))
	for _, svc := range snapshot.Rows {
		live[svc.Name] = svc
	}
	rows := make([]Row, 0, len(choices)+len(live))
	for i, c := range choices {
		row := Row{Name: c.Name, Selection: -1, Enabled: c.Enabled, Pinned: c.Pinned, Source: c.Source}
		if selection != nil {
			row.Selection, row.Edited = i, selection.Edited(i)
		}
		switch svc, ok := live[c.Name]; {
		case ok:
			row.observe(svc, snapshot.Err)
			delete(live, c.Name)
		case !c.Enabled:
			row.State = "Disabled"
		case snapshot.Err != nil:
			row.State = "Unknown"
		default:
			row.State = "Not running"
		}
		rows = append(rows, row)
	}
	for _, svc := range snapshot.Rows {
		if _, ok := live[svc.Name]; ok {
			row := Row{Name: svc.Name, Selection: -1}
			row.observe(svc, snapshot.Err)
			rows = append(rows, row)
		}
	}
	return rows
}

func (r *Row) observe(svc status.Service, err error) {
	r.Source = svc.Source
	if err != nil {
		r.State = "Unknown"
		return
	}
	r.State = svc.Status
	r.Ready = fmt.Sprintf("%d/%d", svc.Ready, svc.Desired)
	r.Ports = strings.Join(svc.Ports, ", ")
}

// Details returns the current pane as searchable, copyable lines.
func Details(s app.Snapshot, selected string, view app.View, filter string) []string {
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
				lines = append(lines, fmt.Sprintf("%-24s %7.1f mCPU    %8.1f MiB", r.Name, u.CPU, mib))
			}
		}
	case app.Overview:
		lines = overview(s, selected)
	}
	if s.DetailErr != nil {
		lines = append(slices.Clone(lines), s.DetailErr.Error())
	}
	if filter == "" {
		return lines
	}
	filter = strings.ToLower(filter)
	var result []string
	for _, line := range lines {
		if strings.Contains(strings.ToLower(line), filter) {
			result = append(result, line)
		}
	}
	return result
}

func overview(s app.Snapshot, name string) []string {
	if name == "" {
		return nil
	}
	var lines []string
	i := slices.IndexFunc(s.Rows, func(r status.Service) bool { return r.Name == name })
	switch {
	case s.Err != nil:
		lines = append(lines, name+"    Live state unavailable")
	case i < 0:
		lines = append(lines, name+"    Not running")
	default:
		r := s.Rows[i]
		lines = append(
			lines,
			fmt.Sprintf("%s    %s    %d/%d ready    %d restarts", name, r.Status, r.Ready, r.Desired, r.Restarts),
		)
		if r.Source != "" {
			lines = append(lines, "Live source    "+r.Source)
		}
		for _, pod := range r.Pods {
			lines = append(lines, fmt.Sprintf("%s    %s    %s", pod.Name, pod.Phase, pod.Node))
		}
		if r.Status == "PortOffline" {
			lines = append(lines, "Port forward offline. Use Repair port forwards in Tools.")
		}
	}
	lines = append(lines, savedSettings(s, name)...)
	for _, key := range slices.Sorted(maps.Keys(s.State.Ports)) {
		b := s.State.Ports[key]
		if !strings.HasPrefix(key, name+":") || b.Local <= 0 {
			continue
		}
		address := fmt.Sprintf("127.0.0.1:%d", b.Local)
		if key == fmt.Sprintf("%s:%d", name, s.State.HTTP[name]) {
			address = "http://" + address
		}
		lines = append(lines, key+"    →    "+address)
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
		from := "project default"
		if s.State.Profile != "" {
			from = "profile " + s.State.Profile
		}
		if c.Pinned {
			lines = append(lines, "Dev session    Enabled by name")
			enabled = c.Default
		}
		if c.Override == "enabled" || c.Override == "disabled" {
			from, enabled = "workspace override", c.Override == "enabled"
		}
		choice := "Disabled"
		if enabled {
			choice = "Enabled"
			source = cmp.Or(source, c.Source)
		}
		lines = append(lines, "Saved selection    "+choice+" ("+from+")")
		break
	}
	if source != "" && source != "none" {
		lines = append(lines, "Next source    "+source)
	}
	return lines
}

func grafanaLines(g *app.GrafanaEndpoints) []string {
	if g == nil {
		return []string{"Connect the lgtm add-on to enable Grafana."}
	}
	var lines []string
	switch {
	case g.Offline:
		lines = append(lines, "Grafana is offline. Use Repair port forwards in Tools.")
	case g.URL == "":
		lines = append(lines, "Enable a host forward for lgtm port 3000.")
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

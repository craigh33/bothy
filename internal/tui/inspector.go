package tui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/craigh33/bothy/internal/cluster"
	"github.com/craigh33/bothy/internal/command"
	"github.com/craigh33/bothy/internal/config"
	"github.com/craigh33/bothy/internal/status"
	"github.com/craigh33/bothy/internal/workspace"
)

type pane int

const (
	overview pane = iota
	logs
	events
	metrics
	grafana
	previous
	warnings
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

// Each request is self-contained. A workspace change must never redirect a
// pending kubectl command to another context or namespace.
func inspect(ctx context.Context, w workspace.Workspace, selected string, view pane) snapshot {
	var s snapshot
	if s.err = readWorkspace(&w); s.err != nil {
		return s
	}
	s.state = w.State
	s.updated = time.Now()
	s.serviceSummary = disabledSummary(&w)
	if w.State.Namespace == "" {
		return s
	}
	if w.Backend == cluster.Existing && (w.State.Phase != stoppedPhase || view == warnings) {
		w.Commands = command.Executor{}
		if s.err = w.CheckContext(ctx); s.err != nil {
			return s
		}
	}
	if w.State.Phase != stoppedPhase {
		s.rows, s.err = status.Services(ctx, &w)
		if s.err != nil {
			return s
		}
	}
	if len(s.rows) == 0 && view != warnings {
		return s
	}
	var row status.Service
	if len(s.rows) > 0 {
		s.index = max(0, slices.IndexFunc(s.rows, func(row status.Service) bool { return row.Name == selected }))
		row = s.rows[s.index]
	}
	switch view {
	case overview:
		s.lines = overviewLines(&w, row)
	case logs, previous:
		s.lines, s.detailErr = logLines(ctx, &w, row, view == previous)
	case events, warnings:
		s.lines, s.detailErr = eventLines(ctx, &w, row, view == warnings)
	case metrics:
		s.detailErr = status.Measure(ctx, &w, s.rows)
	case grafana:
		s.lines = grafanaLines(&w, s.rows, row.Name)
	}
	return s
}

func readWorkspace(w *workspace.Workspace) error {
	data, err := os.ReadFile(w.StatePath)
	var state workspace.State
	switch {
	case errors.Is(err, os.ErrNotExist) && w.State.Namespace == "":
		state = w.State
	case err != nil:
		return err
	default:
		if err = json.Unmarshal(data, &state); err != nil {
			return err
		}
	}
	if state.Namespace == "" && w.State.Namespace == "" && w.File != "" && state.Phase == "" {
		state.Name = w.State.Name
		state.Environment = w.State.Environment
		w.State = state
		return nil
	}
	w.State = state
	if state.Namespace != "bothy-"+w.Owner || state.Runtime == "" || state.Cluster == "" {
		return errors.New("invalid saved workspace")
	}
	w.Namespace = state.Namespace
	if err := w.SelectRuntime(cluster.Options{}); err != nil {
		return err
	}
	if w.Backend == cluster.Existing && state.Kubeconfig == "" ||
		w.Backend != cluster.Existing && !config.Name.MatchString(state.Cluster) {
		return errors.New("invalid saved workspace")
	}
	return nil
}

func overviewLines(w *workspace.Workspace, row status.Service) []string {
	var lines []string
	lines = append(
		lines,
		fmt.Sprintf("%s   %s   %d/%d ready   %d restarts", row.Name, row.Status, row.Ready, row.Desired, row.Restarts),
	)
	if next := w.State.Sources[row.Name]; next != "" {
		lines = append(lines, "Next launch: "+next)
	}
	for _, key := range slices.Sorted(maps.Keys(w.State.Ports)) {
		if !strings.HasPrefix(key, row.Name+":") {
			continue
		}
		b := w.State.Ports[key]
		address := fmt.Sprintf("127.0.0.1:%d", b.Local)
		if key == fmt.Sprintf("%s:%d", row.Name, w.State.HTTP[row.Name]) {
			address = "http://" + address
		}
		lines = append(lines, key+"  →  "+address)
	}
	if row.Status == "PortOffline" {
		lines = append(lines, "Repair with bothy ports --repair -w "+w.Owner)
	}
	if row.Status != readyStatus && row.Status != "PortOffline" {
		lines = append(lines, "Press e for scheduling and startup events, v for previous logs.")
	}
	for _, p := range row.Pods {
		lines = append(lines, fmt.Sprintf("%s   %s   %s", p.Name, p.Phase, p.Node))
	}
	return lines
}

func logLines(ctx context.Context, w *workspace.Workspace, row status.Service, prior bool) ([]string, error) {
	if prior && row.Restarts == 0 {
		return []string{"No restarts in the current pods."}, nil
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
	args := []string{"get", "events", "-o", "json"}
	if warningsOnly {
		args = append(args, "--field-selector=type=Warning")
	}
	data, err := status.Observe(ctx, w, args...)
	if err != nil {
		return nil, err
	}
	return row.Events(data, warningsOnly)
}

func grafanaLines(w *workspace.Workspace, rows []status.Service, name string) []string {
	var lines []string
	monitor := slices.ContainsFunc(
		rows,
		func(r status.Service) bool { return r.Name == "lgtm" && r.Source == addonSource },
	)
	if !monitor {
		return []string{
			"Add lgtm to addons in bothy.yaml and run bothy up.",
			"Use connect: [lgtm] on instrumented apps to set their OTLP endpoint.",
		}
	}
	b, ok := w.State.Ports["lgtm:3000"]
	switch {
	case !ok:
		lines = append(lines, "Enable a host forward for lgtm port 3000 in bothy.yaml.")
	case w.State.Phase == runningPhase && !w.Owns("lgtm:3000", b):
		lines = append(lines, "Grafana offline. Run bothy ports --repair -w "+w.Owner)
	default:
		lines = append(
			lines,
			fmt.Sprintf("http://127.0.0.1:%d/d/bothy-services/bothy-services?var-service=%s", b.Local, name),
		)
	}
	lines = append(lines, "", "From a container: http://lgtm:4318  (OTLP/HTTP)")
	for _, k := range []string{"lgtm:4318", "lgtm:4317"} {
		if port, ok := w.State.Ports[k]; ok {
			protocol := "OTLP/HTTP"
			if k == "lgtm:4317" {
				protocol = "OTLP/gRPC"
			}
			lines = append(lines, fmt.Sprintf("From the host:    http://127.0.0.1:%d  (%s)", port.Local, protocol))
		}
	}
	lines = append(lines, "", "Alloy collects pod logs. Metrics and traces need an instrumented app.")
	return lines
}

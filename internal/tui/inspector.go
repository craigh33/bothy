package tui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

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

var panes = [...]string{"Overview", "Logs", "Events", "Metrics", "Grafana", "Previous logs", "Workspace warnings"}

type snapshot struct {
	state     workspace.State
	rows      []status.Service
	index     int
	lines     []string
	err       error
	detailErr error
	updated   time.Time
}

// Each request is self-contained. A workspace change must never redirect a
// pending kubectl command to another context or namespace.
func inspect(ctx context.Context, w workspace.Workspace, selected string, view pane) (s snapshot) {
	data, err := os.ReadFile(w.StatePath)
	if err != nil {
		s.err = err
		return
	}
	if s.err = json.Unmarshal(data, &s.state); s.err != nil {
		return
	}
	w.State = s.state
	if w.State.Namespace != "bothy-"+w.Owner || !config.Name.MatchString(w.State.Cluster) ||
		(w.State.Runtime != "apple" && w.State.Runtime != "kind") {
		s.err = errors.New("invalid saved workspace")
		return
	}
	w.Namespace, w.Cluster, w.Backend = w.State.Namespace, w.State.Cluster, w.State.Runtime
	w.Dir = filepath.Join(w.Home, "clusters")
	w.Context = w.Cluster
	if w.Backend == "kind" {
		w.Context = "kind-" + w.Cluster
	}
	s.updated = time.Now()
	if w.State.Phase != "stopped" {
		s.rows, s.err = status.Services(ctx, &w)
		if s.err != nil {
			return
		}
	}
	var row status.Service
	if len(s.rows) > 0 {
		for i, r := range s.rows {
			if r.Name == selected {
				s.index = i
				break
			}
		}
		row = s.rows[s.index]
	} else if view != warnings {
		return
	}
	switch view {
	case overview:
		s.lines = append(
			s.lines,
			fmt.Sprintf("%s   %s   %d/%d ready   %d restarts", row.Name, row.Status, row.Ready, row.Desired, row.Restarts),
		)
		if next := w.State.Sources[row.Name]; next != "" {
			s.lines = append(s.lines, "Next launch: "+next)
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
			s.lines = append(s.lines, key+"  →  "+address)
		}
		if row.Status == "PortOffline" {
			s.lines = append(s.lines, "Repair with bothy ports --repair -w "+w.Owner)
		}
		if row.Status != "Ready" && row.Status != "PortOffline" {
			s.lines = append(s.lines, "Press e for scheduling and startup events, v for previous logs.")
		}
		for _, p := range row.Pods {
			s.lines = append(s.lines, fmt.Sprintf("%s   %s   %s", p.Name, p.Phase, p.Node))
		}
	case logs, previous:
		if view == previous && row.Restarts == 0 {
			s.lines = []string{"No restarts in the current pods."}
			return
		}
		args := []string{
			"logs",
			"deployment/" + row.Deployment,
			"--timestamps",
			"--tail=200",
			"--limit-bytes=65536",
			"--pod-running-timeout=2s",
		}
		if view == previous {
			args = append(args, "--previous")
		}
		data, s.detailErr = status.Observe(ctx, &w, args...)
		if s.detailErr == nil && len(data) > 0 {
			s.lines = strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
		}
	case events, warnings:
		args := []string{"get", "events", "-o", "json"}
		if view == warnings {
			args = append(args, "--field-selector=type=Warning")
		}
		data, s.detailErr = status.Observe(ctx, &w, args...)
		if s.detailErr == nil {
			s.lines, s.detailErr = row.Events(data, view == warnings)
		}
	case metrics:
		s.detailErr = status.Measure(ctx, &w, s.rows)
	case grafana:
		monitor := slices.ContainsFunc(
			s.rows,
			func(r status.Service) bool { return r.Name == "lgtm" && r.Source == "add-on" },
		)
		if !monitor {
			s.lines = []string{
				"Add lgtm to addons in bothy.yaml and run bothy up.",
				"Use connect: [lgtm] on instrumented apps to set their OTLP endpoint.",
			}
			return
		}
		b, ok := w.State.Ports["lgtm:3000"]
		switch {
		case !ok:
			s.lines = append(s.lines, "Enable a host forward for lgtm port 3000 in bothy.yaml.")
		case w.State.Phase == "running" && !w.Owns("lgtm:3000", b):
			s.lines = append(s.lines, "Grafana offline. Run bothy ports --repair -w "+w.Owner)
		default:
			s.lines = append(
				s.lines,
				fmt.Sprintf("http://127.0.0.1:%d/d/bothy-services/bothy-services?var-service=%s", b.Local, row.Name),
			)
		}
		s.lines = append(s.lines, "", "From a container: http://lgtm:4318  (OTLP/HTTP)")
		for _, k := range []string{"lgtm:4318", "lgtm:4317"} {
			if port, ok := w.State.Ports[k]; ok {
				protocol := "OTLP/HTTP"
				if k == "lgtm:4317" {
					protocol = "OTLP/gRPC"
				}
				s.lines = append(s.lines, fmt.Sprintf("From the host:    http://127.0.0.1:%d  (%s)", port.Local, protocol))
			}
		}
		s.lines = append(s.lines, "", "Alloy collects pod logs. Metrics and traces need an instrumented app.")
	}
	return
}

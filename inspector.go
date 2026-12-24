package main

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

	"github.com/craigh33/bothy/internal/stack"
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
	state     state
	rows      []serviceStatus
	index     int
	lines     []string
	err       error
	detailErr error
	updated   time.Time
}

// Each request is self-contained. A workspace change must never redirect a
// pending kubectl command to another context or namespace.
func (w workspace) inspect(ctx context.Context, selected string, view pane) (s snapshot) {
	data, err := os.ReadFile(w.path)
	if err != nil {
		s.err = err
		return
	}
	if s.err = json.Unmarshal(data, &s.state); s.err != nil {
		return
	}
	w.state = s.state
	if w.state.Namespace != "bothy-"+w.Owner || !stack.Name.MatchString(w.state.Cluster) || (w.state.Runtime != "apple" && w.state.Runtime != "kind") {
		s.err = errors.New("invalid saved workspace")
		return
	}
	w.Namespace, w.Cluster, w.Backend = w.state.Namespace, w.state.Cluster, w.state.Runtime
	w.Dir = filepath.Join(w.home, "clusters")
	w.Context = w.Cluster
	if w.Backend == "kind" {
		w.Context = "kind-" + w.Cluster
	}
	s.updated = time.Now()
	if w.state.Phase != "stopped" {
		s.rows, s.err = w.services(ctx)
		if s.err != nil {
			return
		}
	}
	var row serviceStatus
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
		s.lines = append(s.lines, fmt.Sprintf("%s   %s   %d/%d ready   %d restarts", row.Name, row.Status, row.Ready, row.Desired, row.Restarts))
		if next := w.state.Sources[row.Name]; next != "" {
			s.lines = append(s.lines, "Next launch: "+next)
		}
		for _, key := range slices.Sorted(maps.Keys(w.state.Ports)) {
			if !strings.HasPrefix(key, row.Name+":") {
				continue
			}
			b := w.state.Ports[key]
			address := fmt.Sprintf("127.0.0.1:%d", b.Local)
			if key == fmt.Sprintf("%s:%d", row.Name, w.state.HTTP[row.Name]) {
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
		for _, p := range row.pods {
			s.lines = append(s.lines, fmt.Sprintf("%s   %s   %s", p.Name, p.Phase, p.Node))
		}
	case logs, previous:
		if view == previous && row.Restarts == 0 {
			s.lines = []string{"No restarts in the current pods."}
			return
		}
		args := []string{"logs", "deployment/" + row.deployment, "--timestamps", "--tail=200", "--limit-bytes=65536", "--pod-running-timeout=2s"}
		if view == previous {
			args = append(args, "--previous")
		}
		data, s.detailErr = w.observe(ctx, args...)
		if s.detailErr == nil && len(data) > 0 {
			s.lines = strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
		}
	case events, warnings:
		args := []string{"get", "events", "-o", "json"}
		if view == warnings {
			args = append(args, "--field-selector=type=Warning")
		}
		data, s.detailErr = w.observe(ctx, args...)
		if s.detailErr == nil {
			s.lines, s.detailErr = row.events(data, view == warnings)
		}
	case metrics:
		s.detailErr = w.measure(ctx, s.rows)
	case grafana:
		monitor := slices.ContainsFunc(s.rows, func(r serviceStatus) bool { return r.Name == "lgtm" && r.Source == "add-on" })
		if !monitor {
			s.lines = []string{"Add lgtm to addons in bothy.yaml and run bothy up.", "Use connect: [lgtm] on instrumented apps to set their OTLP endpoint."}
			return
		}
		b, ok := w.state.Ports["lgtm:3000"]
		switch {
		case !ok:
			s.lines = append(s.lines, "Enable a host forward for lgtm port 3000 in bothy.yaml.")
		case w.state.Phase == "running" && !w.owns("lgtm:3000", b):
			s.lines = append(s.lines, "Grafana offline. Run bothy ports --repair -w "+w.Owner)
		default:
			s.lines = append(s.lines, fmt.Sprintf("http://127.0.0.1:%d/d/bothy-services/bothy-services?var-service=%s", b.Local, row.Name))
		}
		s.lines = append(s.lines, "", "From a container: http://lgtm:4318  (OTLP/HTTP)")
		for _, k := range []string{"lgtm:4318", "lgtm:4317"} {
			if port, ok := w.state.Ports[k]; ok {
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

func (r serviceStatus) events(data []byte, warningsOnly bool) ([]string, error) {
	var result struct {
		Items []struct {
			InvolvedObject struct{ Kind, Name, UID string }
			Metadata       struct{ CreationTimestamp time.Time }
			Series         struct {
				LastObservedTime time.Time
				Count            int
			}
			LastTimestamp, EventTime time.Time
			Reason, Type, Message    string
			Count                    int
		}
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return nil, err
	}
	type event struct {
		at   time.Time
		text string
	}
	var entries []event
	for _, e := range result.Items {
		obj := e.InvolvedObject
		if warningsOnly {
			if e.Type != "Warning" {
				continue
			}
		} else if !(obj.Kind == "Deployment" && obj.Name == r.deployment || obj.Kind == "Service" && obj.Name == r.service) &&
			!(obj.Kind == "Pod" && slices.ContainsFunc(r.pods, func(p pod) bool { return p.Name == obj.Name && (obj.UID == "" || p.UID == obj.UID) })) {
			continue
		}
		at := e.Metadata.CreationTimestamp
		for _, t := range []time.Time{e.LastTimestamp, e.EventTime, e.Series.LastObservedTime} {
			if t.After(at) {
				at = t
			}
		}
		count := ""
		if n := max(e.Count, e.Series.Count); n > 1 {
			count = fmt.Sprintf(" ×%d", n)
		}
		entries = append(entries, event{at, fmt.Sprintf("%s  %s  %s%s  %s  · %s", at.Local().Format("15:04:05"), e.Type, e.Reason, count, strings.Join(strings.Fields(e.Message), " "), obj.Name)})
	}
	slices.SortStableFunc(entries, func(a, b event) int { return a.at.Compare(b.at) })
	var lines []string
	for _, e := range entries[max(0, len(entries)-150):] {
		lines = append(lines, e.text)
	}
	return lines, nil
}

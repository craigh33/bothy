package app

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/host/command"
	"github.com/craigh33/bothy/internal/workspace"
	"github.com/craigh33/bothy/internal/workspace/status"
)

const (
	phaseRunning  = "running"
	phaseStarting = "starting"
	phaseWatching = "watching"
)

// Readiness separates the saved launch phase from observed workload and forward health.
type Readiness struct {
	SchemaVersion  int    `json:"schemaVersion"`
	Runtime        string `json:"runtime"`
	Context        string `json:"context"`
	Namespace      string `json:"namespace"`
	Phase          string `json:"phase"`
	WorkloadsReady bool   `json:"workloadsReady"`
	EndpointsReady bool   `json:"endpointsReady"`
	CleanupPending bool   `json:"cleanupPending"`
	Reason         string `json:"reason"`
	Outcome        string `json:"outcome"`
}

// Wait observes one saved target. It never starts a workspace or changes a failed launch.
func Wait(ctx context.Context, w workspace.Workspace) (Readiness, error) {
	r := Readiness{SchemaVersion: 1, Outcome: "failed", Namespace: w.Namespace, Reason: "no saved launch"}
	if w.State.Namespace == "" {
		return r, errors.New("start this workspace with bothy up first")
	}
	const interval = 500 * time.Millisecond
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	initial := w.State
	for ctx.Err() == nil {
		if err := w.CheckApproval(); err != nil {
			r.Reason = "workspace approval or runner identity changed"
			return r, err
		}
		var err error
		w, err = Open(w)
		if err != nil {
			r.Reason = "cannot read the saved target"
			return r, errors.New(r.Reason)
		}
		s := w.State
		if initial.Attempt != s.Attempt || initial.ApprovalID != s.ApprovalID || initial.Cluster != s.Cluster ||
			initial.Runtime != s.Runtime ||
			initial.ClusterID != s.ClusterID ||
			initial.Kubeconfig != s.Kubeconfig ||
			initial.WatchID != s.WatchID {
			r.Reason = "workspace changed, run bothy wait again"
			return r, errors.New(r.Reason)
		}
		r.Runtime, r.Context, r.Phase, r.CleanupPending = s.Runtime, w.Context, s.Phase, s.CleanupPending
		r.WorkloadsReady, r.EndpointsReady = false, false
		switch s.Phase {
		case phaseStarting:
			r.Reason = "waiting for startup and prerequisites"
		case phaseRunning, phaseWatching:
			r.observe(ctx, &w)
			if r.EndpointsReady && ctx.Err() == nil {
				r.Outcome = "ready"
				return r, nil
			}
		default:
			r.Reason = "workspace is inactive, check bothy status and the launch output"
			return r, errors.New(r.Reason)
		}
		select {
		case <-ctx.Done():
		case <-ticker.C:
		}
	}
	r.Outcome = "cancelled"
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		r.Outcome = "timeout"
	}
	return r, fmt.Errorf("waiting for workspace: %w", ctx.Err())
}

func (r *Readiness) observe(ctx context.Context, w *workspace.Workspace) {
	if w.Backend == cluster.Existing {
		if w.Commands == nil {
			w.Commands = command.Executor{}
		}
		if err := w.CheckContext(ctx); err != nil {
			r.Reason = "cannot verify the saved Kubernetes context"
			return
		}
	}
	rows, err := status.Services(ctx, w)
	if err != nil {
		r.Reason = "cannot read workload health, check the target and permissions"
		return
	}
	if reason := blockedWorkload(w.State, rows); reason != "" {
		r.Reason = reason
		return
	}
	r.WorkloadsReady = true
	for _, key := range slices.Sorted(maps.Keys(w.State.Ports)) {
		if !w.Reachable(ctx, key) {
			r.Reason = key + " forward unavailable, check bothy ports"
			return
		}
	}
	r.EndpointsReady = true
	r.Reason = "ready"
}

func blockedWorkload(s workspace.State, rows []status.Service) string {
	ready := map[string]bool{}
	for _, row := range rows {
		if s.Compose != nil && row.Status == "Completed" {
			ready[row.Name] = true
			continue
		}
		if row.Status != "Ready" && row.Status != "PortOffline" {
			return row.Name + " is not ready, check bothy events --warnings"
		}
		ready[row.Name] = true
	}
	for _, name := range slices.Concat(s.Selected, s.Addons) {
		// The optional node log collector is a DaemonSet, outside the deployment inventory.
		if name == "vector" && slices.Contains(s.Addons, name) {
			continue
		}
		if !ready[name] {
			return "waiting for deployment " + name
		}
	}
	if len(rows) == 0 {
		return "waiting for owned deployments"
	}
	return ""
}

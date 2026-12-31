package tui

import (
	"context"
	"time"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/tui/detail"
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
	selections     []workspace.ServiceSelection
	rows           []status.Service
	index          int
	lines          []string
	err            error
	detailErr      error
	updated        time.Time
}

func inspect(ctx context.Context, w workspace.Workspace, selected string, view pane) snapshot {
	data := app.Inspect(ctx, w, selected, app.View(view))
	return snapshot{
		state: data.State, rows: data.Rows, index: data.Selected,
		serviceSummary: detail.Summary(data), selections: data.Selections,
		lines: detail.Lines(data, app.View(view)),
		err:   data.Err, detailErr: data.DetailErr, updated: data.Updated,
	}
}

package workspace

import (
	"context"
	"errors"
	"slices"
	"strconv"

	"github.com/craigh33/bothy/internal/cloud/function"
	"github.com/craigh33/bothy/internal/project/config"
)

// Invoke uses the launch snapshot and the current binding of the recorded Docker container.
func (w *Workspace) Invoke(ctx context.Context, service, fixture string) (function.Result, error) {
	state := w.State
	if state.Compose == nil || state.Phase != phaseRunning || state.CleanupPending {
		return function.Result{}, errors.New("start a Compose workspace with bothy up before invoking a function")
	}
	target, ok := state.Compose.Functions[service]
	if !ok || !slices.Contains(state.Selected, service) {
		return function.Result{}, errors.New("select a function enabled at launch")
	}
	data, err := target.Fixture(config.ProjectDir(w.File), fixture)
	if err != nil {
		return function.Result{}, err
	}
	rows, err := w.ComposeStatus(ctx)
	if err != nil {
		return function.Result{}, err
	}
	key := service + ":" + strconv.Itoa(target.Port)
	for _, row := range rows {
		if row.Name == service && row.State == "running" && (row.Health == "" || row.Health == "healthy") {
			return target.Invoke(ctx, row.Loopback()[key], data)
		}
	}
	return function.Result{}, errors.New("function container is not running or healthy")
}

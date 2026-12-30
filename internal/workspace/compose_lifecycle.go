package workspace

import (
	"context"
	"crypto/rand"
	"errors"
	"slices"
	"time"

	"github.com/craigh33/bothy/internal/cloud/function"
	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/deploy/compose"
	"github.com/craigh33/bothy/internal/host/command"
	"github.com/craigh33/bothy/internal/host/store"
	"github.com/craigh33/bothy/internal/project/checkout"
	"github.com/craigh33/bothy/internal/project/config"
)

func (w *Workspace) composeEngine(ctx context.Context) (compose.Engine, error) {
	if w.Commands == nil {
		w.Commands = command.Executor{}
	}
	engine, err := compose.Connect(ctx, w.Commands)
	if err != nil {
		return engine, err
	}
	s := w.State
	if s.Namespace != "" &&
		(s.Compose == nil || s.Runtime != compose.Runtime || s.ClusterID != engine.ID || s.Cluster != engine.Context || s.Compose.Project != w.Namespace || s.Compose.Owner == "") {
		return engine, errors.New("restore the original Compose workspace and Docker context")
	}
	return engine, nil
}

// StartCompose holds the workspace lock through preflight, startup and inventory capture.
func (w *Workspace) StartCompose(
	ctx context.Context,
	cfg config.Config,
	opt config.Options,
	target cluster.Options,
) error {
	if w.State.needsCleanup() {
		return errors.New("stop the current workspace with bothy down before starting Compose")
	}
	plan, err := w.composePlan(cfg, opt, target)
	if err != nil {
		return err
	}
	if len(plan.Blockers) > 0 {
		return errors.New(plan.Blockers[0])
	}
	engine, err := w.composeEngine(ctx)
	if err != nil {
		return err
	}
	spec := plan.Compose
	instance := compose.Instance{Project: spec.Project, Owner: rand.Text()}
	if w.State.Compose != nil {
		instance = *w.State.Compose
	}
	live, err := engine.Inventory(ctx, instance)
	if err != nil {
		return err
	}
	if !instance.Matches(live) || len(live.Containers)+len(live.Networks) != 0 {
		return compose.ErrOwnership
	}
	if err = w.prepareQueueKey(cfg.Compose, *spec); err != nil {
		return err
	}
	data, err := engine.Resolve(ctx, checkout.Root(w.File), *cfg.Compose, *spec, instance.Owner)
	if err != nil {
		return err
	}
	instance.Functions = map[string]function.Target{}
	instance.Files = cfg.Compose.Files
	instance.Profiles = spec.Profiles
	w.State = State{Name: cfg.Name, Path: w.File, CheckoutID: w.CheckoutID, Environment: w.State.Environment,
		Namespace: w.Namespace, Cluster: engine.Context, ClusterID: engine.ID, Runtime: compose.Runtime,
		Phase: phaseStarting, Profile: opt.Profile, Compose: &instance, CleanupPending: true}
	for _, svc := range spec.Services {
		w.State.Projects = append(w.State.Projects, svc.Name)
		if svc.Enabled {
			w.State.Selected = append(w.State.Selected, svc.Name)
			if svc.Function != nil {
				instance.Functions[svc.Name] = *svc.Function
			}
		}
	}
	if err = store.Save(w.StatePath, w.State); err != nil {
		return err
	}
	err = engine.Start(ctx, instance, data)
	return w.recordCompose(ctx, engine, err)
}

func (w *Workspace) recordCompose(ctx context.Context, engine compose.Engine, launchErr error) error {
	const recovery = 15 * time.Second
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), recovery)
	defer cancel()
	w.State.Phase = phaseFailed
	live, err := engine.Inventory(cleanup, *w.State.Compose)
	if err != nil {
		return errors.Join(launchErr, err, store.Save(w.StatePath, w.State))
	}
	w.State.Compose = &live
	if launchErr == nil {
		var rows []compose.Workload
		rows, err = engine.Status(cleanup, live)
		if err == nil {
			err = w.updateComposePorts(rows)
		}
		if err == nil {
			err = w.prepareQueues(ctx)
		}
		if err == nil {
			w.State.Phase = phaseRunning
			w.State.CleanupPending = false
		}
	}
	return errors.Join(launchErr, err, store.Save(w.StatePath, w.State))
}

func (w *Workspace) updateComposePorts(rows []compose.Workload) error {
	w.State.Ports = map[string]Binding{}
	var names []string
	for _, row := range rows {
		names = append(names, row.Name)
		for key, port := range row.Loopback() {
			w.State.Ports[key] = Binding{Service: row.Name, Local: port}
		}
	}
	if !slices.Equal(names, w.State.Selected) {
		return compose.ErrOwnership
	}
	return nil
}

// ComposeStatus refuses to inspect replaced containers on a different daemon.
func (w *Workspace) ComposeStatus(ctx context.Context) ([]compose.Workload, error) {
	if w.State.Compose == nil {
		return nil, compose.ErrOwnership
	}
	engine, err := w.composeEngine(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := engine.Status(ctx, *w.State.Compose)
	if err == nil {
		err = w.updateComposePorts(rows)
	}
	return rows, err
}

// StopCompose requires the same local engine and recorded resources even if files changed.
func (w *Workspace) StopCompose(ctx context.Context) error {
	if w.State.Compose == nil {
		return compose.ErrOwnership
	}
	engine, err := w.composeEngine(ctx)
	if err != nil {
		return err
	}
	i := *w.State.Compose
	if w.State.Phase == phaseStarting {
		i, err = engine.Inventory(ctx, i)
		if err != nil {
			return err
		}
	}
	before := i
	err = engine.Stop(ctx, &i)
	if err != nil && i.Matches(before) {
		return err
	}
	w.State.Compose = &i
	w.State.Phase = Stopped
	if err != nil {
		w.State.Phase = phaseFailed
	}
	w.State.Selected = nil
	w.State.CleanupPending = err != nil
	w.State.Ports = nil
	return errors.Join(err, store.Save(w.StatePath, w.State))
}

func (w *Workspace) applyCompose(ctx context.Context, change Transition) (err error) {
	lock, err := w.LockForChange(ctx)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, lock.Close()) }()
	if change.Action == Stop {
		return w.StopCompose(ctx)
	}
	cfg, err := config.Read(w.File, false)
	if err != nil || cfg.Compose == nil || change.Action != Start {
		return errors.New("reopen the Compose project")
	}
	if err = w.CheckApproval(); err != nil {
		return err
	}
	opt := config.Options{File: w.File, Profile: w.State.Profile}
	var target cluster.Options
	if launch := change.Launch; launch != nil {
		opt.Profile = launch.Profile
		opt.Published = launch.Published
		target = launch.Target
	}
	return w.StartCompose(ctx, cfg, opt, target)
}

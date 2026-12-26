package workspace

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"

	"github.com/craigh33/bothy/internal/cluster"
	"github.com/craigh33/bothy/internal/config"
)

// Transition identifies the workspace and launch the user confirmed.
type Transition struct {
	File      string `json:"file"`
	Namespace string `json:"namespace"`
	State     State  `json:"state"`
	Action    string `json:"action"`
}

const (
	Start   = "start"
	Stop    = "stop"
	Restart = "restart"
	Watch   = "watch"
	Unwatch = "unwatch"
)

// Allows reports the actions that can be applied to this launch.
func (s State) Allows(action string) bool {
	switch action {
	case Start:
		return !s.active()
	case Stop:
		return s.Namespace != "" && s.Phase != "stopped"
	case Restart:
		return s.Phase == phaseRunning || s.Phase == phaseWatching
	case Watch:
		return s.Phase != phaseStarting && !s.Allows(Unwatch)
	case Unwatch:
		return s.Phase == phaseWatching && s.WatchConfig
	}
	return false
}

func (s State) sameLaunch(other State) bool {
	return s.Namespace == other.Namespace && s.Path == other.Path &&
		s.Environment == other.Environment && s.Runtime == other.Runtime &&
		s.Cluster == other.Cluster && s.ClusterID == other.ClusterID && s.Kubeconfig == other.Kubeconfig &&
		s.WatchID == other.WatchID && s.Profile == other.Profile && s.Published == other.Published &&
		slices.Equal(s.DevServices, other.DevServices) && s.WatchConfig == other.WatchConfig
}

// LockForChange asks a development session to finish before taking its launch lock.
// Check again under the lock in case someone else started a different workspace session.
func (w *Workspace) LockForChange(ctx context.Context) (*os.File, error) {
	before := w.State
	if before.Phase == phaseWatching {
		if err := w.StopWatch(ctx); err != nil {
			return nil, err
		}
	}
	lock, err := w.Open(before.Environment, w.Namespace, true)
	if err != nil {
		return nil, err
	}
	ended := before.Phase == phaseWatching && w.State.Phase == phaseWatchEnded
	if !before.sameLaunch(w.State) || before.Phase != w.State.Phase && !ended {
		return nil, errors.Join(errors.New("workspace changed, check its status and try again"), lock.Close())
	}
	return lock, nil
}

func (w *Workspace) openTransition(change Transition) error {
	if change.Namespace == "" || !filepath.IsAbs(change.File) {
		return errors.New("missing workspace identity")
	}
	w.File = change.File
	if _, err := w.Open(change.State.Environment, change.Namespace, false); err != nil {
		return err
	}
	state := w.State
	if !state.sameLaunch(change.State) || state.Phase != change.State.Phase || !state.Allows(change.Action) {
		return errors.New("workspace changed, reopen workspace actions")
	}
	if change.Action != Stop {
		file, err := filepath.EvalSymlinks(w.File)
		if err != nil {
			return err
		}
		if file != w.File {
			return errors.New("workspace path changed, reopen the project")
		}
	}
	return w.SelectRuntime(cluster.Options{})
}

// Apply runs a confirmed action with the same launch lock, configuration and
// Kubernetes ownership checks as up, dev and down.
func (w *Workspace) Apply(ctx context.Context, change Transition) (err error) {
	if err = w.openTransition(change); err != nil {
		return err
	}
	state := w.State
	opt := config.Options{Profile: state.Profile, Published: state.Published, File: w.File, Sources: state.Sources}
	dev := change.Action == Watch || change.Action == Restart && state.Phase == phaseWatching
	if dev && state.Phase == phaseWatching {
		opt.Services = state.DevServices
	}
	if change.Action == Restart || change.Action == Unwatch || change.Action == Watch && state.Phase == phaseWatching {
		if err = w.validateReplacement(opt); err != nil {
			return err
		}
	}
	lock, err := w.LockForChange(ctx)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, lock.Close()) }()
	if change.Action == Stop || change.Action == Restart {
		if err = w.Bind(); err != nil {
			return err
		}
		if err = w.Operate("down", nil); err != nil || change.Action == Stop {
			return err
		}
	}
	if dev {
		return w.Launch(actionDev, opt, change.Action == Watch || state.WatchConfig)
	}
	return w.Launch("up", opt, false)
}

// Render the candidate before tearing down a running workspace. This also
// catches builds that require an explicit registry for this invocation.
func (w *Workspace) validateReplacement(opt config.Options) (err error) {
	cfg, err := w.resolve(opt)
	if err != nil {
		return err
	}
	preview := *w
	preview.Out, err = os.MkdirTemp(filepath.Join(w.Root, "deployments/k8s/overlays"), ".bothy-preview-")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(preview.Out)) }()
	if err = preview.Bind(); err != nil {
		return err
	}
	preview.ports = map[string]Binding{}
	preview.reserved = map[int]bool{}
	if err = preview.configurePorts(cfg, true); err != nil {
		return err
	}
	return preview.checkTools()
}

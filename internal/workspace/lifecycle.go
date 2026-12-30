package workspace

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/deploy/compose"
	"github.com/craigh33/bothy/internal/project/config"
)

var errReviewChanged = errors.New("configuration or service selection changed, review the action again")

// Transition identifies the workspace and launch the user confirmed.
type Transition struct {
	ReviewID  string         `json:"reviewID,omitempty"`
	File      string         `json:"file"`
	Namespace string         `json:"namespace"`
	State     State          `json:"state"`
	Action    string         `json:"action"`
	Launch    *LaunchOptions `json:"launch,omitempty"`
}

// LaunchOptions specifies an explicit up or dev invocation. Target settings
// such as a registry are passed to the worker only for this invocation.
type LaunchOptions struct {
	Profile     string          `json:"profile,omitempty"`
	Services    []string        `json:"services,omitempty"`
	Published   bool            `json:"published,omitempty"`
	WatchConfig bool            `json:"watchConfig,omitempty"`
	Target      cluster.Options `json:"target,omitzero"`
}

const (
	Stopped = "stopped"
	Start   = "start"
	Develop = actionDev
	Stop    = "stop"
	Restart = "restart"
	Watch   = "watch"
	Unwatch = "unwatch"
)

func (o LaunchOptions) validate(action, phase string) error {
	if action != Start && action != Develop {
		return errors.New("only up and dev accept launch options")
	}
	if action == Start && (len(o.Services) != 0 || o.WatchConfig) {
		return errors.New("named services and --watch-config require bothy dev")
	}
	if phase == phaseWatching || phase == phaseStarting {
		return errors.New("stop the current launch or watch first")
	}
	return nil
}

// Allows reports the actions that can be applied to this launch.
func (s State) Allows(action string) bool {
	if s.Attempt.ID != "" || s.Compose != nil && action != Start && action != Stop {
		return false
	}
	switch action {
	case Start:
		return !s.active()
	case Stop:
		return s.Namespace != "" && s.Phase != Stopped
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
	return s.Attempt == other.Attempt && s.ApprovalID == other.ApprovalID &&
		s.Namespace == other.Namespace && s.Path == other.Path && s.CheckoutID == other.CheckoutID &&
		maps.Equal(s.External, other.External) &&
		s.Environment == other.Environment && s.Runtime == other.Runtime &&
		s.Cluster == other.Cluster && s.ClusterID == other.ClusterID && s.Kubeconfig == other.Kubeconfig &&
		s.WatchID == other.WatchID && s.Profile == other.Profile && s.Published == other.Published &&
		slices.Equal(s.DevServices, other.DevServices) && s.WatchConfig == other.WatchConfig
}

// LockForChange asks a development session to finish before taking its launch lock.
// Check again under the lock in case someone else started a different workspace session.
func (w *Workspace) LockForChange(ctx context.Context) (*os.File, error) {
	if err := w.CheckApproval(); err != nil {
		return nil, err
	}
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
	if w.reviewed != nil && !maps.Equal(before.Sources, w.State.Sources) {
		return nil, errors.Join(errReviewChanged, lock.Close())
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
	if change.Launch != nil {
		env, err := Environment(change.State.Environment)
		if err != nil {
			return err
		}
		change.State.Environment = env
	}
	w.File = change.File
	if _, err := w.Open(change.State.Environment, change.Namespace, false); err != nil {
		return err
	}
	state := w.State
	if state.Attempt.ID != "" {
		return errors.New("use --attempt ID in the CLI for runner workspaces")
	}
	if change.ReviewID != "" {
		w.reviewed = w.watchFiles(config.Options{})
		if change.ReviewID != w.reviewID(w.reviewed) {
			return errReviewChanged
		}
	}
	if !state.sameLaunch(change.State) || state.Phase != change.State.Phase ||
		change.Launch == nil && !state.Allows(change.Action) {
		return errors.New("workspace changed, reopen workspace actions")
	}
	return w.transitionTarget(change)
}

func (w *Workspace) transitionTarget(change Transition) error {
	state := w.State
	var target cluster.Options
	if change.Launch != nil {
		if err := change.Launch.validate(change.Action, state.Phase); err != nil {
			return err
		}
		target = change.Launch.Target
	}
	if change.Action == Stop && state.Compose != nil {
		return nil
	}
	if change.Action == Stop {
		return w.SelectRuntime(target)
	}
	file, err := filepath.EvalSymlinks(w.File)
	if err != nil {
		return err
	}
	if file != w.File {
		return errors.New("workspace path changed, reopen the project")
	}
	if err := w.CheckCheckout(); err != nil {
		return err
	}
	if cfg, readErr := config.Read(w.File, false); readErr == nil && cfg.Compose != nil {
		if change.Action != Start {
			return errors.New("use start or stop for Compose")
		}
		w.Backend = compose.Runtime
		return nil
	}
	return w.SelectRuntime(target)
}

// Apply runs a confirmed action with the same launch lock, configuration and
// Kubernetes ownership checks as up, dev and down.
func (w *Workspace) Apply(ctx context.Context, change Transition) error {
	defer func() { w.reviewed = nil }()
	if err := w.openTransition(change); err != nil {
		return err
	}
	if w.Backend == compose.Runtime || w.State.Compose != nil {
		return w.applyCompose(ctx, change)
	}
	return w.applyKubernetes(ctx, change)
}

func (w *Workspace) applyKubernetes(ctx context.Context, change Transition) (err error) {
	state := w.State
	opt := config.Options{Profile: w.Profile(), Published: state.Published, File: w.File, Sources: state.Sources}
	replaceDev := state.Phase == phaseWatching && (change.Action == Watch || change.Action == Restart)
	if replaceDev {
		opt.Services = state.DevServices
	}
	if change.Action == Restart || change.Action == Unwatch || replaceDev {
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
	dev := change.Action == Watch || replaceDev
	watch := change.Action == Watch || state.WatchConfig
	if launch := change.Launch; launch != nil {
		opt = config.Options{Profile: launch.Profile, Services: launch.Services, Published: launch.Published}
		dev, watch = change.Action == Develop, launch.WatchConfig
	}
	if dev {
		return w.Launch(actionDev, opt, watch)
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

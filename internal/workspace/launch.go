package workspace

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/deploy/helm"
	"github.com/craigh33/bothy/internal/host/store"
	"github.com/craigh33/bothy/internal/project/config"
)

const (
	actionDev = "dev"

	phaseFailed     = "failed"
	phaseWatchEnded = "watch ended"
	phaseRunning    = "running"
	phaseStarting   = "starting"
	phaseWatching   = "watching"
)

type launchSelection struct {
	profile, watchID       string
	devServices            []string
	published, watchConfig bool
}

// Launch applies source and service choices while holding the workspace launch lock.
func (w *Workspace) Launch(action string, opt config.Options, watch bool) error {
	if w.Attempt.ID != "" {
		if action != "up" || watch || w.State.Namespace != "" || w.Backend != cluster.Existing || w.Approval != nil {
			return errors.New("runner attempts require a fresh one-shot launch on an existing cluster")
		}
		w.Attempt = w.Attempt.WithClaim()
	}
	if w.Approval != nil && (action != "up" || watch) {
		return errors.New("only one-shot up is available for approved launches")
	}
	opt.File = w.File
	if opt.Profile == "" {
		opt.Profile = w.defaults.Current.Profile
	}
	ctx := context.Background()
	var changes *configWatch
	if action == actionDev {
		var stop context.CancelFunc
		ctx, stop = signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
		defer stop()
	}
	if watch {
		changes = w.watchFiles(opt)
	}
	cfg, err := w.resolve(opt)
	if err != nil {
		return err
	}
	w.selection = launchSelection{profile: opt.Profile, published: opt.Published}
	if action == actionDev {
		w.selection.devServices = slices.Clone(opt.Services)
		w.selection.watchConfig = watch
		var stop context.CancelFunc
		ctx, stop = context.WithCancel(ctx)
		defer stop()
		closeWatch, err := w.listenStop(stop)
		if err != nil {
			return err
		}
		defer closeWatch()
	}
	if !watch {
		return w.launchOnce(ctx, action, cfg, nil)
	}
	for {
		changes.current, changes.next = cfg, nil
		if err = w.launchOnce(ctx, action, cfg, changes); err != nil || changes.next == nil {
			return err
		}
		cfg = *changes.next
	}
}

func (w *Workspace) resolve(opt config.Options) (config.Config, error) {
	if err := w.CheckApproval(); err != nil {
		return config.Config{}, err
	}
	if err := w.CheckCheckout(); err != nil {
		return config.Config{}, err
	}
	cfg, err := config.Read(opt.File, false)
	if err != nil {
		return cfg, err
	}
	opt.Enabled, err = w.ServiceOverrides()
	if err != nil {
		return cfg, err
	}
	if err = w.applyDefaults(&opt); err != nil {
		return cfg, err
	}
	if err = cfg.Resolve(opt); err != nil {
		return cfg, err
	}
	return cfg, w.validateOwnership(cfg)
}

func (w *Workspace) launchOnce(ctx context.Context, action string, c config.Config, changes *configWatch) error {
	if err := w.CheckApproval(); err != nil {
		return err
	}
	if c.Addons[config.MongoDB].Preset && w.Backend == cluster.Existing {
		return errors.New("the MongoDB preset requires a Bothy-managed local cluster")
	}
	live := action == actionDev || action == "up"
	configChanged := w.Backend == cluster.Existing && w.Kubeconfig != w.State.Kubeconfig
	if live && w.State.needsCleanup() &&
		(w.Provider != w.State.Runtime || w.Cluster != w.State.Cluster || configChanged) {
		return errors.New("run bothy down before changing cluster or runtime")
	}
	fmt.Fprintln(os.Stderr, "Bothy ·", State{Name: c.Name, Environment: w.State.Environment})
	var err error
	w.Out, err = os.MkdirTemp(filepath.Join(w.Root, "deployments/k8s/overlays"), ".bothy-")
	if err != nil {
		return err
	}
	defer func() {
		if err := os.RemoveAll(w.Out); err != nil {
			fmt.Fprintln(os.Stderr, "bothy cleanup:", err)
		}
	}()
	if err = w.Bind(); err != nil {
		return err
	}
	w.ports = map[string]Binding{}
	w.reserved = map[int]bool{}
	if live && w.Backend == cluster.Existing {
		if err = w.PinContext(); err != nil {
			return err
		}
	}
	if live {
		return w.launchLive(ctx, action, c, changes)
	}
	if err = w.configurePorts(c, false); err != nil {
		return err
	}
	if action == "render" {
		return w.Skaffold("render")
	}
	return w.check(true)
}

func (w *Workspace) launchLive(ctx context.Context, action string, c config.Config, changes *configWatch) (err error) {
	setup, err := store.Lock(filepath.Join(w.Home, "setup.lock"), false)
	if err != nil {
		return err
	}
	defer func() {
		if setup != nil {
			err = errors.Join(err, setup.Close())
		}
	}()
	if err = w.reservePorts(); err != nil {
		return err
	}
	if err = w.configurePorts(c, true); err != nil {
		return err
	}
	if err = w.check(false); err != nil {
		return err
	}
	if err = w.CheckApproval(); err != nil {
		return err
	}
	if err = w.SetupNamespace(); err != nil {
		return err
	}
	if err = w.beginLaunch(c); err != nil {
		return err
	}
	defer func() {
		if err != nil && (w.State.Phase == phaseStarting || w.State.Phase == phaseWatching) {
			w.State.Phase = phaseFailed
			w.State.Ports = nil
			err = errors.Join(err, store.Save(w.StatePath, w.State))
		}
	}()
	if err = w.reconcile(c); err != nil {
		return err
	}
	err = setup.Close()
	setup = nil
	if err != nil {
		return err
	}
	return w.deploy(ctx, action, changes)
}

func (s State) needsCleanup() bool {
	// Older records only have the launch phase and previously selected workloads.
	return s.CleanupPending || s.active() || len(s.Releases) > 0 ||
		len(s.Selected) > 0 && (s.Phase == phaseFailed || s.Phase == phaseWatchEnded)
}

func (s State) active() bool {
	return slices.Contains([]string{phaseRunning, phaseStarting, phaseWatching}, s.Phase)
}

func (w *Workspace) configurePorts(c config.Config, live bool) error {
	if err := w.CheckApproval(); err != nil {
		return err
	}
	if err := w.Configure(c, live, w.allocate); err != nil {
		return err
	}
	if w.Backend == cluster.Existing {
		if slices.Contains(w.Plan.Addons, "inotify") || slices.Contains(w.Plan.Addons, "sealed-secrets") {
			return errors.New("inotify and the sealed-secrets controller require a Bothy-managed cluster")
		}
		if slices.Contains(w.Plan.Addons, config.LGTM) && slices.Contains(w.Plan.Addons, config.Ministack) {
			return errors.New(
				"the MiniStack and LGTM combination installs a node log collector and requires a Bothy-managed cluster",
			)
		}
	}
	for key, b := range w.ports {
		name, _, _ := strings.Cut(key, ":")
		if r, ok := w.Plan.Releases[name]; ok {
			b.Service = r.Service
			w.ports[key] = b
		}
	}
	return nil
}

func (w *Workspace) beginLaunch(c config.Config) error {
	if err := w.CheckApproval(); err != nil {
		return err
	}
	if slices.Contains(w.Plan.Presets, "kafka") {
		if kafka, ok := w.ports["kafka:29092"]; ok {
			kafka.Advertised = true
			w.ports["kafka:29092"] = kafka
		}
	}
	w.stop(w.State.Ports)
	w.State = State{
		Attempt:          w.Attempt,
		ApprovalID:       w.ApprovalID,
		ConnectionChecks: connectionChecks(c),
		External:         c.External,
		CheckoutID:       w.CheckoutID,
		CleanupPending:   true,
		ClusterID:        w.ClusterID,

		Profile:     w.selection.profile,
		DevServices: w.selection.devServices,
		Published:   w.selection.published,
		WatchConfig: w.selection.watchConfig,
		WatchID:     w.selection.watchID,

		Releases:    w.State.Releases,
		Name:        c.Name,
		Environment: w.State.Environment,
		Path:        w.File,
		Runtime:     w.Provider,
		Cluster:     w.Cluster,
		Namespace:   w.Namespace,
		Phase:       phaseStarting,
		Ports:       w.ports,
		Sources:     w.State.Sources,
		Selected:    w.State.Selected,
		Addons:      w.State.pendingAddons(w.Plan.Addons),
		Builds:      w.Plan.Build,
		Projects:    slices.Sorted(maps.Keys(c.Projects)),
	}
	if w.Backend == cluster.Existing {
		w.State.Kubeconfig = w.Kubeconfig
	}
	return store.Save(w.StatePath, w.State)
}

func (w *Workspace) reconcile(c config.Config) error {
	if err := w.CheckApproval(); err != nil {
		return err
	}
	if w.Attempt.ID != "" {
		if err := w.GuardAttempt(); err != nil {
			return err
		}
	}
	if err := w.Provision(); err != nil {
		return err
	}
	if err := helm.Reconcile(&w.Target, w.Plan.Releases, w.State.Releases); err != nil {
		return err
	}
	selected := slices.Clone(w.Plan.Extensions)
	for n, p := range c.Projects {
		if *p.Deploy {
			selected = append(selected, n)
		}
	}
	for _, n := range w.State.Selected {
		_, wasHelm := w.State.Releases[n]
		_, isHelm := w.Plan.Releases[n]
		if (!slices.Contains(selected, n) || isHelm && !wasHelm) && config.Name.MatchString(n) {
			if err := w.Commands.Run(
				w.Kube("delete", "deployment,service", "-l", w.Selector()+",bothy.dev/project="+n),
			); err != nil {
				return err
			}
		}
	}
	if err := w.reconcileAddons(); err != nil {
		return err
	}
	w.State.HTTP = w.httpPorts(c)
	w.State.Releases = w.Plan.Releases
	w.State.Selected = selected
	return store.Save(w.StatePath, w.State)
}

func (w *Workspace) deploy(ctx context.Context, action string, changes *configWatch) error {
	if err := w.CheckApproval(); err != nil {
		return err
	}
	if err := w.Prepare(); err != nil {
		return err
	}
	if err := w.CheckApproval(); err != nil {
		return err
	}
	if action == actionDev {
		// Later saves belong to the interactive watcher after the reviewed launch.
		w.reviewed = nil
		return w.runDev(ctx, changes)
	}
	if err := w.Skaffold("run"); err != nil {
		return err
	}
	if err := w.forward(w.ports); err != nil {
		return err
	}
	w.State.Phase = phaseRunning
	if err := store.Save(w.StatePath, w.State); err != nil {
		return err
	}
	PrintPorts(w.State.Ports)
	fmt.Fprintln(os.Stdout, "Ready. Run bothy down to stop.")
	return nil
}

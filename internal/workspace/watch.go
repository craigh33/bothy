package workspace

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/craigh33/bothy/internal/deploy/helm"
	"github.com/craigh33/bothy/internal/host/store"
	"github.com/craigh33/bothy/internal/project/config"
	"github.com/craigh33/bothy/internal/project/infrastructure"
)

// Poll content so saves via rename, deletion and re-creation behave identically.
type configWatch struct {
	opts          config.Options
	paths         []string
	seen, pending [sha256.Size]byte
	current       config.Config
	next          *config.Config
	stages        []string
}

// ReviewID binds a confirmation to the observed state, configuration and service switches.
func (w *Workspace) ReviewID() string {
	return w.reviewID(w.watchFiles(config.Options{}))
}

func (w *Workspace) reviewID(inputs *configWatch) string {
	state := w.State
	if state.Namespace == "" {
		state.Name = ""
	}
	sum := sha256.New()
	sum.Write(inputs.seen[:])
	if h, _, err := infrastructure.Load(w.File); err == nil && h.Current != nil {
		sum.Write(h.Bytes())
	}
	if err := json.NewEncoder(sum).Encode(state); err != nil {
		return ""
	}
	return hex.EncodeToString(sum.Sum(nil))
}

func (w *Workspace) watchFiles(opt config.Options) *configWatch {
	changes := &configWatch{opts: opt, paths: []string{
		w.File,
		strings.TrimSuffix(w.File, filepath.Ext(w.File)) + ".local.yaml",
		filepath.Join(w.DataDir, ServicesFile),
		filepath.Join(w.DataDir, defaultsFile),
	}}
	changes.seen = changes.digest()
	return changes
}

func (c *configWatch) digest() [sha256.Size]byte {
	hash := sha256.New()
	for _, file := range c.paths {
		data, err := os.ReadFile(file)
		if err != nil {
			// The UI and its worker may use different spellings of the same state directory.
			var pathErr *os.PathError
			if errors.As(err, &pathErr) {
				err = pathErr.Err
			}
			fmt.Fprintf(hash, "error:%v\x00", err)
			continue
		}
		fmt.Fprintf(hash, "%d:", len(data))
		hash.Write(data)
	}
	var sum [sha256.Size]byte
	hash.Sum(sum[:0])
	return sum
}

// Wait for two consecutive identical samples before reading a candidate.
func (c *configWatch) changed() bool {
	digest := c.digest()
	if digest != c.pending {
		c.pending = digest
		return false
	}
	if digest == c.seen {
		return false
	}
	c.seen = digest
	return true
}

func (c *configWatch) prepare(w *Workspace) (err error) {
	cfg, err := w.resolve(c.opts)
	if err != nil || reflect.DeepEqual(c.current, cfg) {
		return err
	}
	if !reflect.DeepEqual(c.current.Imported, cfg.Imported) {
		return errors.New("infrastructure changed, restart development after reviewing the plan")
	}
	candidate := *w
	candidate.Out, err = os.MkdirTemp(filepath.Dir(w.Out), ".bothy-preview-")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(candidate.Out)) }()
	candidate.ports = map[string]Binding{}
	candidate.reserved = map[int]bool{}
	if err = candidate.configurePorts(cfg, true); err != nil {
		return err
	}
	if err = candidate.checkTools(); err != nil {
		return err
	}
	if err = w.Verify(); err != nil {
		return err
	}
	if err = helm.Reconcile(&candidate.Target, candidate.Plan.Releases, nil); err != nil {
		return err
	}
	if c.digest() == c.seen {
		c.next = &cfg
	}
	return nil
}

func (w *Workspace) runDev(ctx context.Context, changes *configWatch) error {
	session, cancel := context.WithCancel(ctx)
	defer cancel()
	active := w.Stack
	started := make(chan struct{})
	done := make(chan error, 1)
	if changes == nil {
		go func() { done <- active.Dev(session, func() { close(started) }) }()
	} else {
		active.Plan.Stages = slices.DeleteFunc(
			slices.Clone(w.Plan.Stages),
			func(stage string) bool { return slices.Contains(changes.stages, stage) },
		)
		go func() { done <- active.Watch(session, started) }()
	}
	var err error
	select {
	case err = <-done:
	case <-started:
		w.State.Phase = phaseWatching
		if err = store.Save(w.StatePath, w.State); err != nil {
			cancel()
			return errors.Join(err, <-done)
		}
		if ready := w.WatchReady; ready != nil {
			w.WatchReady = nil
			ready()
		}
		if changes != nil {
			changes.stages = w.Plan.Stages
			fmt.Fprintln(os.Stderr, "Watching configuration and workspace service switches.")
		}
		err = w.monitorDev(session, cancel, changes, done)
	}
	if err != nil && (session.Err() == nil || !errors.Is(err, context.Canceled)) {
		return err
	}
	if changes == nil {
		w.State.Phase = phaseWatchEnded
		w.State.Ports = nil
		return store.Save(w.StatePath, w.State)
	}
	if ctx.Err() == nil && changes.next != nil {
		return nil
	}
	changes.next = nil
	return w.endWatch()
}

func (w *Workspace) monitorDev(
	session context.Context,
	cancel context.CancelFunc,
	changes *configWatch,
	done <-chan error,
) error {
	forwards, stop := context.WithCancel(session)
	updates := make(chan forwardUpdate)
	var workers sync.WaitGroup
	for key, b := range w.State.Ports {
		workers.Add(1)
		go func() {
			defer workers.Done()
			w.watchForward(forwards, key, b, updates)
		}()
	}
	defer func() { stop(); workers.Wait() }()
	const interval = 350 * time.Millisecond
	tick := time.NewTicker(interval)
	defer tick.Stop()
	for {
		select {
		case err := <-done:
			return err
		case update := <-updates:
			b := w.State.Ports[update.key]
			b.PID = update.pid
			w.State.Ports[update.key] = b
			if err := store.Save(w.StatePath, w.State); err != nil {
				cancel()
				return errors.Join(err, <-done)
			}
			if b.PID > 0 {
				fmt.Fprintf(os.Stdout, "%-28s 127.0.0.1:%d\n", update.key, b.Local)
			}
		case <-tick.C:
			if changes == nil || session.Err() != nil || !changes.changed() {
				continue
			}
			if err := changes.prepare(w); err != nil {
				fmt.Fprintln(os.Stderr, "Config reload skipped:", err)
				continue
			}
			if changes.next != nil {
				fmt.Fprintln(os.Stderr, "Reloading workspace…")
				cancel()
			}
		}
	}
}

func (w *Workspace) endWatch() error {
	if err := w.Verify(); err != nil {
		return err
	}
	if err := helm.Reconcile(&w.Target, w.Plan.Releases, nil); err != nil {
		return err
	}
	if err := w.Skaffold("delete"); err != nil {
		return err
	}
	w.State.Phase = phaseWatchEnded
	w.State.Ports = nil
	return store.Save(w.StatePath, w.State)
}

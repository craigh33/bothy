package workspace

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/craigh33/bothy/internal/config"
	"github.com/craigh33/bothy/internal/helm"
	"github.com/craigh33/bothy/internal/store"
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

func (w *Workspace) watchFiles(opt config.Options) *configWatch {
	changes := &configWatch{opts: opt, paths: []string{
		w.File,
		strings.TrimSuffix(w.File, filepath.Ext(w.File)) + ".local.yaml",
		filepath.Join(w.DataDir, ServicesFile),
	}}
	changes.seen = changes.digest()
	return changes
}

func (c *configWatch) digest() [sha256.Size]byte {
	hash := sha256.New()
	for _, file := range c.paths {
		data, err := os.ReadFile(file)
		if err != nil {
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

func (w *Workspace) notifyWatchReady() {
	if ready := w.WatchReady; ready != nil {
		w.WatchReady = nil
		ready()
	}
}

func (c *configWatch) run(ctx context.Context, w *Workspace) error {
	session, cancel := context.WithCancel(ctx)
	defer cancel()
	active := w.Stack
	active.Plan.Stages = slices.DeleteFunc(
		slices.Clone(w.Plan.Stages),
		func(stage string) bool { return slices.Contains(c.stages, stage) },
	)
	ready := make(chan struct{})
	done := make(chan error, 1)
	go func() { done <- active.Watch(session, ready) }()
	const interval = 350 * time.Millisecond
	tick := time.NewTicker(interval)
	defer tick.Stop()
	var samples <-chan time.Time
	var err error
watching:
	for {
		select {
		case err = <-done:
			break watching
		case <-ready:
			ready = nil
			w.notifyWatchReady()
			c.stages = w.Plan.Stages
			samples = tick.C
			fmt.Fprintln(os.Stderr, "Watching configuration and workspace service switches.")
		case <-samples:
			if session.Err() != nil || !c.changed() {
				continue
			}
			if err := c.prepare(w); err != nil {
				fmt.Fprintln(os.Stderr, "Config reload skipped:", err)
				continue
			}
			if c.next != nil {
				fmt.Fprintln(os.Stderr, "Reloading workspace…")
				cancel()
			}
		}
	}

	if err != nil && (session.Err() == nil || !errors.Is(err, context.Canceled)) {
		return err
	}
	if ctx.Err() == nil && c.next != nil {
		return nil
	}
	c.next = nil
	return w.endWatch()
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

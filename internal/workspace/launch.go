package workspace

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/craigh33/bothy/internal/command"
	"github.com/craigh33/bothy/internal/config"
	"github.com/craigh33/bothy/internal/helm"
	"github.com/craigh33/bothy/internal/store"
)

// Launch renders or deploys a resolved configuration while protecting shared setup.
func (w *Workspace) Launch(action string, c config.Config) (err error) {
	live := action == "dev" || action == "up"
	if live && (len(w.State.Releases) > 0 || slices.Contains([]string{"running", "starting", "watching"}, w.State.Phase)) &&
		(w.Backend != w.State.Runtime || w.Cluster != w.State.Cluster) {
		return errors.New("run bothy down before changing cluster or runtime")
	}
	fmt.Fprintln(os.Stderr, "Bothy ·", State{Name: c.Name, Environment: w.State.Environment})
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
	var setup *os.File
	if live {
		setup, err = store.Lock(filepath.Join(w.Home, "setup.lock"), false)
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
	}
	if err = w.Configure(c, live, w.allocate); err != nil {
		return err
	}
	for key, b := range w.ports {
		name, _, _ := strings.Cut(key, ":")
		if r, ok := w.Plan.Releases[name]; ok {
			b.Service = r.Service
			w.ports[key] = b
		}
	}
	if action == "render" {
		return w.Skaffold("render")
	}
	if err = w.check(!live); err != nil || !live {
		return err
	}
	if slices.Contains(w.Plan.Presets, "kafka") {
		if kafka, ok := w.ports["kafka:29092"]; ok {
			kafka.Advertised = true
			w.ports["kafka:29092"] = kafka
		}
	}
	w.stop(w.State.Ports)
	previous := w.State.Selected
	w.State = State{
		Releases:    w.State.Releases,
		Name:        c.Name,
		Environment: w.State.Environment,
		Path:        w.File,
		Runtime:     w.Backend,
		Cluster:     w.Cluster,
		Namespace:   w.Namespace,
		Phase:       "starting",
		Ports:       w.ports,
		Sources:     w.State.Sources,
		Selected:    previous,
		Builds:      w.Plan.Build,
		Projects:    slices.Sorted(maps.Keys(c.Projects)),
	}
	if err = store.Save(w.StatePath, w.State); err != nil {
		return err
	}
	defer func() {
		if err != nil && w.State.Phase == "starting" {
			w.State.Phase = "failed"
			w.State.Ports = nil
			err = errors.Join(err, store.Save(w.StatePath, w.State))
		}
	}()
	if err = w.Setup(); err != nil {
		return err
	}
	if err = helm.Reconcile(&w.Target, w.Plan.Releases, w.State.Releases); err != nil {
		return err
	}
	selected := slices.Clone(w.Plan.Extensions)
	for n, p := range c.Projects {
		if *p.Deploy {
			selected = append(selected, n)
		}
	}
	for _, n := range previous {
		_, wasHelm := w.State.Releases[n]
		_, isHelm := w.Plan.Releases[n]
		if (!slices.Contains(selected, n) || isHelm && !wasHelm) && config.Name.MatchString(n) {
			if err = command.Run(
				w.Kube("delete", "deployment,service", "-l", "bothy.dev/workspace="+w.Owner+",bothy.dev/project="+n),
			); err != nil {
				return err
			}
		}
	}
	w.State.HTTP = map[string]int{}
	for name, p := range c.Projects {
		if *p.Deploy && p.HTTPPort != 0 {
			w.State.HTTP[name] = p.HTTPPort
		}
	}
	w.State.Releases = w.Plan.Releases
	w.State.Selected = selected
	if err = store.Save(w.StatePath, w.State); err != nil {
		return err
	}
	err = setup.Close()
	setup = nil
	if err != nil {
		return err
	}
	if err = w.Prepare(); err != nil {
		return err
	}
	if action == "dev" {
		w.State.Phase = "watching"
		if err = store.Save(w.StatePath, w.State); err != nil {
			return err
		}
		interrupts := make(chan os.Signal, 1)
		signal.Notify(interrupts, os.Interrupt, syscall.SIGTERM)
		defer signal.Stop(interrupts)
		err = w.Skaffold("dev")
		w.State.Phase = "watch ended"
		w.State.Ports = nil
		return errors.Join(err, store.Save(w.StatePath, w.State))
	}
	if err = w.Skaffold("run"); err != nil {
		return err
	}
	if err = w.forward(w.ports); err != nil {
		return err
	}
	w.State.Phase = "running"
	if err = store.Save(w.StatePath, w.State); err != nil {
		return err
	}
	PrintPorts(w.State.Ports)
	fmt.Println("Ready. Run bothy down to stop.")
	return nil
}

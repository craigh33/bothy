package app

import (
	"cmp"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/project/config"
	"github.com/craigh33/bothy/internal/workspace"
)

// Workspaces returns launched workspaces by name and reports any unreadable or invalid records.
func Workspaces(home string) ([]workspace.State, bool, error) {
	list, err := workspace.List(home)
	if err != nil {
		return nil, false, err
	}
	incomplete := list.Unreadable != nil
	var states []workspace.State
	for _, s := range list.States {
		if s.Namespace == "" {
			continue
		}
		w := workspace.Workspace{Home: home, File: s.Path, State: s}
		if !filepath.IsAbs(s.Path) || s.Namespace != "bothy-"+workspace.ID(s.Path, s.Environment) ||
			selectTarget(&w) != nil {
			incomplete = true
			continue
		}
		states = append(states, s)
	}
	slices.SortFunc(states, func(a, b workspace.State) int {
		return cmp.Or(strings.Compare(a.String(), b.String()), strings.Compare(a.Namespace, b.Namespace))
	})
	return states, incomplete, nil
}

// Open refreshes a workspace without taking its launch lock or selecting a process-wide context.
func Open(w workspace.Workspace) (workspace.Workspace, error) {
	before := w.State
	id := workspace.ID(w.File, before.Environment)
	namespace := "bothy-" + id
	if w.Home == "" || !filepath.IsAbs(w.File) || before.Path != "" && before.Path != w.File ||
		w.Owner != "" && w.Owner != id ||
		w.Namespace != "" && w.Namespace != namespace ||
		before.Namespace != "" && before.Namespace != namespace {
		return w, errors.New("invalid workspace identity")
	}
	if before.Namespace != "" {
		if _, err := os.Stat(filepath.Join(w.Home, "stacks", id, "state.json")); err != nil {
			return w, err
		}
	}
	if _, err := w.Open(before.Environment, namespace, false); err != nil {
		return w, err
	}
	w.State.ReviewID = w.ReviewID()
	s := w.State
	if s.Namespace == "" && before.Namespace == "" && s.Phase == "" {
		w.State.Name = before.Name
		return w, nil
	}
	if s.Namespace != namespace || s.Path != w.File {
		return w, errors.New("invalid saved workspace")
	}
	if s.CheckoutID != "" {
		if err := w.CheckCheckout(); err != nil {
			return w, err
		}
	}
	err := selectTarget(&w)
	return w, err
}

func selectTarget(w *workspace.Workspace) error {
	if w.State.Runtime == "" || w.State.Cluster == "" {
		return errors.New("missing saved runtime or cluster")
	}
	if w.State.Compose != nil {
		w.Backend, w.Cluster, w.Context = w.State.Runtime, w.State.Cluster, w.State.Cluster
		return nil
	}
	if err := w.SelectRuntime(cluster.Options{}); err != nil {
		return err
	}
	if w.Backend != cluster.Existing && !config.Name.MatchString(w.State.Cluster) {
		return errors.New("invalid saved cluster")
	}
	return nil
}

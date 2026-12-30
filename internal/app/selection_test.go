package app

import (
	"errors"
	"maps"
	"os"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/host/store"
	"github.com/craigh33/bothy/internal/workspace"
)

func serviceWorkspace(t *testing.T) workspace.Workspace {
	t.Helper()
	w := savedWorkspace(t, t.TempDir(), "preview")
	const cfg = "name: shop\nprofiles: {site: [web]}\nprojects: {api: {}, web: {}, worker: {}}\n"
	if err := os.WriteFile(w.File, []byte(cfg), 0600); err != nil {
		t.Fatal(err)
	}
	w.State.Phase, w.State.WatchConfig, w.State.Profile = "watching", true, "site"
	if err := store.Save(w.StatePath, w.State); err != nil {
		t.Fatal(err)
	}
	return w
}

func TestSelectionWatching(t *testing.T) {
	for _, tc := range []struct {
		phase       string
		watch, want bool
	}{
		{"starting", true, true},
		{"starting", false, false},
		{"watching", true, true},
		{"watching", false, false},
		{"watch ended", true, false},
		{"failed", true, false},
	} {
		var s Selection
		s.w.State.Phase, s.w.State.WatchConfig = tc.phase, tc.watch
		if got := s.Watching(); got != tc.want {
			t.Errorf("Watching() for %s, watchConfig=%t: got %t, want %t", tc.phase, tc.watch, got, tc.want)
		}
	}
}

func TestSelectionToggle(t *testing.T) {
	w := serviceWorkspace(t)
	if err := w.SetServices([]string{"api"}, "disable"); err != nil {
		t.Fatal(err)
	}
	s, err := OpenSelection(w)
	if err != nil {
		t.Fatal(err)
	}
	if !s.Watching() || s.Changed() || s.Rows[0].Enabled || !s.Rows[1].Enabled {
		t.Fatal(s.Rows)
	}
	if err = s.Toggle(0); err != nil || !s.Changed() || !s.Rows[0].Enabled {
		t.Fatal(s.Rows, err)
	}
	if err = s.Toggle(0); err != nil || s.Changed() || s.Rows[0].Override != "disabled" {
		t.Fatal(s.Rows, err)
	}
	if err = s.Reset(0); err != nil || !s.Edited(0) || s.Rows[0].Enabled {
		t.Fatal(s.Rows, err)
	}
	if err = s.Save(); err != nil || s.Changed() {
		t.Fatal(s.Rows, err)
	}
	if got, err := w.ServiceOverrides(); err != nil || len(got) != 0 {
		t.Fatal(got, err)
	}
}

func TestSelectionSave(t *testing.T) {
	w := serviceWorkspace(t)
	s, err := OpenSelection(w)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Toggle(0); err != nil {
		t.Fatal(err)
	}
	if err = w.SetServices([]string{"worker"}, "enable"); err != nil {
		t.Fatal(err)
	}
	if err = s.Save(); err != nil || s.Changed() || !s.Rows[2].Enabled {
		t.Fatal(s.Rows, err)
	}
	if err = s.Toggle(0); err != nil {
		t.Fatal(err)
	}
	if err = s.Save(); err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"api": false, "worker": true}
	if got, err := w.ServiceOverrides(); err != nil || !maps.Equal(got, want) {
		t.Fatal(got, err)
	}
}

func TestSelectionConflict(t *testing.T) {
	w := serviceWorkspace(t)
	w.State.DevServices = []string{"worker"}
	if err := store.Save(w.StatePath, w.State); err != nil {
		t.Fatal(err)
	}
	s, err := OpenSelection(w)
	if err != nil {
		t.Fatal(err)
	}
	if !errors.Is(s.Toggle(2), ErrPinned) || !errors.Is(s.Reset(2), ErrPinned) || s.Changed() {
		t.Fatal("edited a pinned service")
	}
	if err = s.Toggle(0); err != nil {
		t.Fatal(err)
	}
	if err = w.SetServices([]string{"api"}, "disable"); err != nil {
		t.Fatal(err)
	}
	if err = s.Save(); err == nil || !strings.Contains(err.Error(), "api changed") {
		t.Fatal("accepted concurrent edit", err)
	}
	w.State.Phase = "stopped"
	if err = store.Save(w.StatePath, w.State); err != nil {
		t.Fatal(err)
	}
	if err = s.Save(); !errors.Is(err, ErrLaunchChanged) {
		t.Fatal("accepted changed launch options", err)
	}
}

func TestSelectionSaveChangedLaunch(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*workspace.State)
	}{
		{"watch enabled", func(s *workspace.State) { s.WatchConfig = false }},
		{"watch restarted", func(s *workspace.State) { s.WatchID = "original" }},
		{"phase", func(s *workspace.State) { s.Phase = "running" }},
		{"cluster", func(s *workspace.State) { s.Cluster = "other" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := serviceWorkspace(t)
			before := w.State
			tc.change(&before)
			if err := store.Save(w.StatePath, before); err != nil {
				t.Fatal(err)
			}
			s, err := OpenSelection(w)
			if err != nil {
				t.Fatal(err)
			}
			if err = s.Toggle(0); err != nil {
				t.Fatal(err)
			}
			if err = store.Save(w.StatePath, w.State); err != nil {
				t.Fatal(err)
			}
			if err = s.Save(); !errors.Is(err, ErrLaunchChanged) {
				t.Fatal("accepted a new launch", s.Rows, err)
			}
			if overrides, err := w.ServiceOverrides(); err != nil || len(overrides) > 0 {
				t.Fatal(overrides, err)
			}
		})
	}
}

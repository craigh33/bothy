package app

import (
	"errors"
	"fmt"
	"slices"

	"github.com/craigh33/bothy/internal/config"
	"github.com/craigh33/bothy/internal/workspace"
)

var (
	ErrPinned        = errors.New("project is pinned by this session")
	ErrLaunchChanged = errors.New("launch options changed")
)

// Selection stages service switches against the workspace as it was opened.
type Selection struct {
	Rows     []workspace.ServiceSelection
	original []workspace.ServiceSelection
	w        workspace.Workspace
}

func serviceOptions(state workspace.State) config.Options {
	opts := config.Options{Profile: state.Profile, Published: state.Published}
	switch state.Phase {
	case "running", "watching", "starting":
		opts.Services = state.DevServices
	}
	return opts
}

// OpenSelection reads the current launch options and saved project overrides.
func OpenSelection(w workspace.Workspace) (*Selection, error) {
	w, err := Open(w)
	if err != nil {
		return nil, err
	}
	rows, err := w.ServiceSelections(serviceOptions(w.State))
	if err != nil {
		return nil, err
	}
	return &Selection{Rows: slices.Clone(rows), original: rows, w: w}, nil
}

// State reports the launch associated with the current selection.
func (s *Selection) State() workspace.State { return s.w.State }

// Watching reports whether the current launch watches saved switches.
func (s *Selection) Watching() bool { return s.w.State.Allows(workspace.Unwatch) }

// Changed reports whether any edits are pending.
func (s *Selection) Changed() bool { return !slices.Equal(s.original, s.Rows) }

// Edited reports whether a project's override has changed.
func (s *Selection) Edited(index int) bool {
	return s.Rows[index].Override != s.original[index].Override
}

// Toggle switches a project on or off. A second toggle restores the saved override.
func (s *Selection) Toggle(index int) error { return s.edit(index, false) }

// Reset removes an override even when it matches the profile or project default.
func (s *Selection) Reset(index int) error { return s.edit(index, true) }

func (s *Selection) edit(index int, reset bool) error {
	if index < 0 || index >= len(s.Rows) {
		return errors.New("invalid service index")
	}
	row := &s.Rows[index]
	if row.Pinned {
		return ErrPinned
	}
	if reset {
		row.Enabled, row.Override = row.Default, "default"
		return nil
	}
	row.Enabled = !row.Enabled
	switch {
	case row.Enabled == s.original[index].Enabled:
		row.Override = s.original[index].Override
	case row.Enabled:
		row.Override = "enabled"
	default:
		row.Override = "disabled"
	}
	return nil
}

// Save rechecks the launch and commits edited overrides under the workspace writer lock.
func (s *Selection) Save() error {
	w, err := Open(s.w)
	if err != nil {
		return err
	}
	before, now := serviceOptions(s.w.State), serviceOptions(w.State)
	if now.Profile != before.Profile || now.Published != before.Published ||
		!slices.Equal(now.Services, before.Services) {
		return ErrLaunchChanged
	}
	if err := w.SaveServiceSelections(now, s.original, s.Rows); err != nil {
		return err
	}
	s.w = w
	// Re-resolve sources after enabling projects and include concurrent changes to untouched rows.
	rows, err := w.ServiceSelections(now)
	if err != nil {
		return fmt.Errorf("service changes saved but refresh failed: %w", err)
	}
	s.Rows, s.original = rows, slices.Clone(rows)
	return nil
}

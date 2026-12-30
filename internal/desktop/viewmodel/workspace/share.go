package workspace

import (
	"context"
	"errors"
	"slices"

	"github.com/craigh33/bothy/internal/app/sharing"
	"github.com/craigh33/bothy/internal/desktop/i18n"
	"github.com/craigh33/bothy/internal/project/config"
	"github.com/craigh33/bothy/internal/workspace"
)

// ShareReview binds a one-use platform proposal to the selected desktop workspace.
type ShareReview struct {
	intent        *sharing.Intent
	file, project string
	opened        uint64
}

// Lines returns the inherited access policy and deployment for confirmation.
func (r ShareReview) Lines() []string { return r.intent.Lines(i18n.T) }

// Managed reports whether the selected service belongs to the project.
func (m *Workspace) Managed() bool {
	return m.Snapshot.SelectionErr == nil &&
		slices.ContainsFunc(m.Snapshot.Selections, func(row workspace.ServiceSelection) bool {
			return row.Name == m.Selected && row.Owner == config.OwnerBothy
		})
}

// CanShare checks availability without contacting the platform.
func (m *Workspace) CanShare() bool {
	return m.Managed() && m.broker.Enabled() && !m.closed.Load() && m.Busy == ""
}

// ReviewShare requests a proposal on explicit menu selection. It never publishes.
func (m *Workspace) ReviewShare(ctx context.Context, show func(ShareReview)) {
	if !m.CanShare() || m.rejectDirty() {
		return
	}
	m.cancelRead()
	review := ShareReview{file: m.Current.File, project: m.Selected, opened: m.Opened}
	broker := m.broker
	m.Problem, m.Notice, m.Busy = "", "", i18n.T("Checking preview access…")
	m.changed()
	go func() {
		proposal, err := broker.Request(ctx, review.file, review.project)
		m.post(func() {
			m.Busy = ""
			if err != nil {
				m.Problem = i18n.T("Preview unavailable or permission denied.")
				m.changed()
				return
			}
			review.intent = proposal
			m.changed()
			show(review)
		})
	}()
}

// ConfirmShare consumes a proposal and only submits it for the reviewed selection.
func (m *Workspace) ConfirmShare(ctx context.Context, r ShareReview, confirmed bool, show func(string)) {
	if m.closed.Load() || r.intent == nil {
		return
	}
	if !confirmed || !m.CanShare() || r.opened != m.Opened || r.file != m.Current.File || r.project != m.Selected ||
		m.rejectDirty() {
		_, _ = r.intent.Confirm(ctx, false)
		m.Notice = i18n.T("Sharing cancelled.")
		m.changed()
		return
	}
	m.cancelRead()
	m.Problem, m.Notice, m.Busy = "", "", i18n.T("Publishing preview…")
	m.changed()
	go func() {
		address, err := r.intent.Confirm(ctx, true)
		m.post(func() {
			m.Busy = ""
			switch {
			case errors.Is(err, sharing.ErrPending):
				m.Notice = i18n.T("Preview pending. Review and confirm the same attempt again to activate it.")
			case errors.Is(err, sharing.ErrUnknown):
				m.Notice = i18n.T("Publication status unknown. Check with the platform before retrying.")
			case err != nil:
				m.Problem = i18n.T("Preview unavailable or permission denied.")
			default:
				show(address)
			}
			m.changed()
		})
	}()
}

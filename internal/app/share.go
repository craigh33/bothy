package app

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	previewbroker "github.com/craigh33/bothy/internal/preview/broker"
	"github.com/craigh33/bothy/internal/project/config"
)

var (
	ErrShareDenied    = previewbroker.ErrDenied
	ErrSharePending   = previewbroker.ErrPending
	ErrShareUnknown   = previewbroker.ErrUnknown
	ErrShareCancelled = errors.New("preview sharing cancelled")
)

// PreviewBroker delegates both authorization and publication to the trusted platform.
type PreviewBroker struct {
	Available func() bool
	Review    func(context.Context, string, string) (previewbroker.Offer, error)
	Publish   func(context.Context, string, string, previewbroker.Offer) (previewbroker.Offer, error)
}

// PlatformPreviews uses machine settings independently of the project.
func PlatformPreviews() PreviewBroker {
	return PreviewBroker{
		Available: previewbroker.Available,
		Review:    previewbroker.Review,
		Publish:   previewbroker.Publish,
	}
}

// Enabled checks local integration availability without requesting a review.
func (b PreviewBroker) Enabled() bool {
	return b.Available != nil && b.Review != nil && b.Publish != nil && b.Available()
}

// ShareIntent retains one broker decision for the exact project under review.
type ShareIntent struct {
	broker        PreviewBroker
	file, project string
	offer         previewbroker.Offer
	used          atomic.Bool
}

// ShareDetails is the visible subset of a platform offer. It excludes the broker's comparison ID.
type ShareDetails struct {
	Project   string `json:"project"`
	URL       string `json:"url"`
	Owner     string `json:"owner"`
	Audience  string `json:"audience"`
	Revision  string `json:"revision"`
	Target    string `json:"target"`
	ExpiresAt string `json:"expiresAt"`
}

// Details returns the platform's proposal independently of any team link.
func (r *ShareIntent) Details() ShareDetails {
	o := r.offer
	return ShareDetails{
		Project:   r.project,
		URL:       o.URL,
		Owner:     o.Owner,
		Audience:  o.Audience,
		Revision:  o.Revision,
		Target:    o.Target,
		ExpiresAt: o.ExpiresAt,
	}
}

// Lines gives every interactive client the same confirmation fields.
func (r *ShareIntent) Lines(t func(string, ...any) string) []string {
	d := r.Details()
	return []string{t("Service") + "  " + d.Project, t("Target") + "  " + d.Target, t("Owner") + "  " + d.Owner,
		t("Audience") + "  " + d.Audience, t("Revision") + "  " + d.Revision, t("Expires") + "  " + d.ExpiresAt,
		t("Proposed URL") + "  " + d.URL}
}

// Request is only called after the user explicitly chooses Share.
func (b PreviewBroker) Request(ctx context.Context, file, project string) (*ShareIntent, error) {
	intent := &ShareIntent{file: file, project: project, broker: b}
	if ctx.Err() != nil {
		return nil, ErrShareCancelled
	}
	if !intent.allowed() {
		return nil, ErrShareDenied
	}
	offer, err := b.Review(ctx, file, project)
	if ctx.Err() != nil {
		return nil, ErrShareCancelled
	}
	if err != nil || !offer.Valid(time.Now()) {
		return nil, ErrShareDenied
	}
	intent.offer = offer
	return intent, nil
}

func (r *ShareIntent) allowed() bool {
	if !r.broker.Enabled() {
		return false
	}
	cfg, err := config.Read(r.file, false)
	return err == nil && cfg.Projects[r.project] != nil
}

// Confirm consumes the review once, including on cancellation or failed authorization.
func (r *ShareIntent) Confirm(ctx context.Context, confirmed bool) (string, error) {
	if r == nil || r.used.Swap(true) {
		return "", ErrShareDenied
	}
	if !confirmed || ctx.Err() != nil {
		return "", ErrShareCancelled
	}
	if !r.allowed() || !r.offer.Valid(time.Now()) {
		return "", ErrShareDenied
	}
	published, err := r.broker.Publish(ctx, r.file, r.project, r.offer)
	if errors.Is(err, previewbroker.ErrPending) {
		return "", ErrSharePending
	}
	if errors.Is(err, previewbroker.ErrUnknown) {
		return "", ErrShareUnknown
	}
	if err != nil || published != r.offer {
		return "", ErrShareDenied
	}
	return published.URL, nil
}

package sharing

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	previewbroker "github.com/craigh33/bothy/internal/preview/broker"
	"github.com/craigh33/bothy/internal/project/config"
)

var (
	ErrDenied    = previewbroker.ErrDenied
	ErrPending   = previewbroker.ErrPending
	ErrUnknown   = previewbroker.ErrUnknown
	ErrCancelled = errors.New("preview sharing cancelled")
)

// Broker delegates both authorization and publication to the trusted platform.
type Broker struct {
	Available func() bool
	Review    func(context.Context, string, string) (previewbroker.Offer, error)
	Publish   func(context.Context, string, string, previewbroker.Offer) (previewbroker.Offer, error)
}

// Platform uses machine settings independently of the project.
func Platform() Broker {
	return Broker{
		Available: previewbroker.Available,
		Review:    previewbroker.Review,
		Publish:   previewbroker.Publish,
	}
}

// Enabled checks local integration availability without requesting a review.
func (b Broker) Enabled() bool {
	return b.Available != nil && b.Review != nil && b.Publish != nil && b.Available()
}

// Intent retains one broker decision for the exact project under review.
type Intent struct {
	broker        Broker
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
func (r *Intent) Details() ShareDetails {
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
func (r *Intent) Lines(t func(string, ...any) string) []string {
	d := r.Details()
	return []string{t("Service") + "  " + d.Project, t("Target") + "  " + d.Target, t("Owner") + "  " + d.Owner,
		t("Audience") + "  " + d.Audience, t("Revision") + "  " + d.Revision, t("Expires") + "  " + d.ExpiresAt,
		t("Proposed URL") + "  " + d.URL}
}

// Request is only called after the user explicitly chooses Share.
func (b Broker) Request(ctx context.Context, file, project string) (*Intent, error) {
	intent := &Intent{file: file, project: project, broker: b}
	if ctx.Err() != nil {
		return nil, ErrCancelled
	}
	if !intent.allowed() {
		return nil, ErrDenied
	}
	offer, err := b.Review(ctx, file, project)
	if ctx.Err() != nil {
		return nil, ErrCancelled
	}
	if err != nil || !offer.Valid(time.Now()) {
		return nil, ErrDenied
	}
	intent.offer = offer
	return intent, nil
}

func (r *Intent) allowed() bool {
	if !r.broker.Enabled() {
		return false
	}
	cfg, err := config.Read(r.file, false)
	return err == nil && cfg.Projects[r.project] != nil
}

// Confirm consumes the review once, including on cancellation or failed authorization.
func (r *Intent) Confirm(ctx context.Context, confirmed bool) (string, error) {
	if r == nil || r.used.Swap(true) {
		return "", ErrDenied
	}
	if !confirmed || ctx.Err() != nil {
		return "", ErrCancelled
	}
	if !r.allowed() || !r.offer.Valid(time.Now()) {
		return "", ErrDenied
	}
	published, err := r.broker.Publish(ctx, r.file, r.project, r.offer)
	if errors.Is(err, previewbroker.ErrPending) {
		return "", ErrPending
	}
	if errors.Is(err, previewbroker.ErrUnknown) {
		return "", ErrUnknown
	}
	if err != nil || published != r.offer {
		return "", ErrDenied
	}
	return published.URL, nil
}

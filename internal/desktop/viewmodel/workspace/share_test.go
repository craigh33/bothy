package workspace

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/craigh33/bothy/internal/app/sharing"
	previewbroker "github.com/craigh33/bothy/internal/preview/broker"
)

func TestReviewShare(t *testing.T) {
	m, w, q := testModel(t)
	m.Open(w)
	q.next(t)()
	offer := previewbroker.Offer{
		ID:        "attempt-3",
		URL:       "https://app.review.invalid",
		Owner:     "owner",
		Audience:  "Members",
		Revision:  "c56",
		Target:    "shop/api",
		ExpiresAt: time.Now().Add(time.Hour).UTC().Format(time.RFC3339),
	}
	var requests, published int
	enabled := false
	m.broker = sharing.Broker{
		Available: func() bool { return enabled },
		Review:    func(context.Context, string, string) (previewbroker.Offer, error) { requests++; return offer, nil },
		Publish: func(_ context.Context, _, _ string, reviewed previewbroker.Offer) (previewbroker.Offer, error) {
			published++
			return reviewed, nil
		},
	}
	var review ShareReview
	display := func(r ShareReview) { review = r }
	var address string
	show := func(url string) { address = url }
	m.ReviewShare(t.Context(), display)
	if requests != 0 || m.CanShare() {
		t.Fatal("unconfigured broker")
	}
	enabled = true
	if !m.CanShare() || requests != 0 {
		t.Fatal("background request or disabled action")
	}
	m.ReviewShare(t.Context(), display)
	q.next(t)()
	if published != 0 || review.intent == nil || !strings.Contains(strings.Join(review.Lines(), ""), offer.Audience) {
		t.Fatal("missing review")
	}
	m.ConfirmShare(t.Context(), review, false, show)
	if published != 0 || m.Notice == "" {
		t.Fatal("missing cancellation")
	}
	m.ReviewShare(t.Context(), display)
	q.next(t)()
	enabled = false
	m.ConfirmShare(t.Context(), review, true, show)
	if published != 0 || address != "" {
		t.Fatal("revoked offer accepted")
	}
	enabled = true
	m.ReviewShare(t.Context(), display)
	q.next(t)()
	m.ConfirmShare(t.Context(), review, true, show)
	q.next(t)()
	if published != 1 || address != offer.URL {
		t.Fatal(address)
	}
	for _, tc := range []struct {
		err  error
		want string
	}{{sharing.ErrPending, "confirm"}, {sharing.ErrUnknown, "unknown"}} {
		address = ""
		m.broker.Publish = func(context.Context, string, string, previewbroker.Offer) (previewbroker.Offer, error) {
			return previewbroker.Offer{}, tc.err
		}
		m.ReviewShare(t.Context(), display)
		q.next(t)()
		m.ConfirmShare(t.Context(), review, true, show)
		q.next(t)()
		if address != "" || m.Problem != "" || !strings.Contains(m.Notice, tc.want) {
			t.Fatal(address, m.Problem, m.Notice)
		}
	}
}

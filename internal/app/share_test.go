package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	previewbroker "github.com/craigh33/bothy/internal/preview/broker"
)

func TestShareIntent(t *testing.T) {
	file := filepath.Join(t.TempDir(), "bothy.yaml")
	data := "projects: {api: {image: nginx, preview: {url: https://unverified.invalid, owner: Untrusted, audience: Everyone}}}"
	if err := os.WriteFile(file, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	offer := previewbroker.Offer{
		ID:        "attempt-1",
		URL:       "https://api.preview.invalid",
		Owner:     "shop-team",
		Audience:  "Members",
		Revision:  "123abc",
		Target:    "team/ci-123/api",
		ExpiresAt: time.Now().Add(time.Hour).UTC().Format(time.RFC3339),
	}
	var reviews, published int
	enabled := true
	broker := PreviewBroker{
		Available: func() bool { return enabled },
		Review: func(context.Context, string, string) (previewbroker.Offer, error) {
			reviews++
			return offer, nil
		},
		Publish: func(_ context.Context, f, name string, approved previewbroker.Offer) (previewbroker.Offer, error) {
			if f != file || name != "api" || approved != offer {
				t.Fatal(f, name, approved)
			}
			published++
			return approved, nil
		},
	}
	if _, err := broker.Request(t.Context(), file, "other"); !errors.Is(err, ErrShareDenied) || reviews != 0 {
		t.Fatal("unmanaged project", err)
	}
	intent, err := broker.Request(t.Context(), file, "api")
	if err != nil {
		t.Fatal(err)
	}
	if published != 0 || intent.Details().Audience != offer.Audience {
		t.Fatal("early publication or inherited project metadata")
	}
	if _, err = intent.Confirm(t.Context(), false); !errors.Is(err, ErrShareCancelled) {
		t.Fatal(err)
	}
	if _, err = intent.Confirm(t.Context(), true); !errors.Is(err, ErrShareDenied) || published != 0 {
		t.Fatal("cancelled offer reused", err)
	}
	intent, err = broker.Request(t.Context(), file, "api")
	if err != nil {
		t.Fatal(err)
	}
	enabled = false
	if _, err = intent.Confirm(t.Context(), true); !errors.Is(err, ErrShareDenied) || published != 0 {
		t.Fatal("revoked authority", err)
	}
	enabled = true
	intent, err = broker.Request(t.Context(), file, "api")
	if err != nil {
		t.Fatal(err)
	}
	if address, err := intent.Confirm(t.Context(), true); err != nil || address != offer.URL || published != 1 {
		t.Fatal(address, err)
	}
	if _, err = intent.Confirm(t.Context(), true); !errors.Is(err, ErrShareDenied) || published != 1 {
		t.Fatal("repeated publish", err)
	}
}

func TestShareDenied(t *testing.T) {
	file := filepath.Join(t.TempDir(), "bothy.yaml")
	if err := os.WriteFile(file, []byte("projects: {api: {image: nginx}}"), 0600); err != nil {
		t.Fatal(err)
	}
	offer := previewbroker.Offer{
		ID:        "one",
		URL:       "https://team.invalid",
		Owner:     "team",
		Audience:  "Members",
		Revision:  "abc",
		Target:    "team/api",
		ExpiresAt: time.Now().Add(time.Hour).UTC().Format(time.RFC3339),
	}
	for _, tc := range []struct {
		name      string
		err, want error
	}{
		{"replacement", nil, ErrShareDenied},
		{"revoked", previewbroker.ErrDenied, ErrShareDenied},
		{"pending", previewbroker.ErrPending, ErrSharePending},
		{"unknown", previewbroker.ErrUnknown, ErrShareUnknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			broker := PreviewBroker{
				Available: func() bool { return true },
				Review:    func(context.Context, string, string) (previewbroker.Offer, error) { return offer, nil },
				Publish: func(_ context.Context, _, _ string, reviewed previewbroker.Offer) (previewbroker.Offer, error) {
					reviewed.ID = "replacement"
					return reviewed, tc.err
				},
			}
			intent, err := broker.Request(t.Context(), file, "api")
			if err != nil {
				t.Fatal(err)
			}
			if url, err := intent.Confirm(t.Context(), true); !errors.Is(err, tc.want) || url != "" {
				t.Fatal(url, err)
			}
		})
	}
}

func TestShareLines(t *testing.T) {
	offer := previewbroker.Offer{
		ID:        "approved",
		URL:       "https://api.preview.invalid",
		Owner:     "shop-team",
		Audience:  "Members",
		Revision:  "123abc",
		Target:    "team/ci-123/api",
		ExpiresAt: time.Now().Add(time.Hour).UTC().Format(time.RFC3339),
	}
	intent := ShareIntent{project: "api", offer: offer}
	lines := strings.Join(intent.Lines(fmt.Sprintf), " ")
	if strings.Contains(lines, "Everyone") || strings.Contains(lines, "Untrusted") {
		t.Fatal(lines)
	}
	for _, value := range []string{offer.URL, offer.Owner, offer.Audience, offer.Target, offer.Revision, offer.ExpiresAt} {
		if !strings.Contains(lines, value) {
			t.Fatal("incomplete review", lines)
		}
	}
}

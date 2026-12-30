package tui

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/app/sharing"
	previewbroker "github.com/craigh33/bothy/internal/preview/broker"
)

func TestSharePreview(t *testing.T) {
	d := switchDashboard(t)
	offer := previewbroker.Offer{
		ID:        "attempt-2",
		URL:       "https://web.team.invalid",
		Owner:     "web-team",
		Audience:  "Team",
		Revision:  "def",
		Target:    "ci/web",
		ExpiresAt: time.Now().Add(time.Hour).UTC().Format(time.RFC3339),
	}
	var reviews, published int
	enabled := true
	d.broker = sharing.Broker{
		Available: func() bool { return enabled },
		Review:    func(context.Context, string, string) (previewbroker.Offer, error) { reviews++; return offer, nil },
		Publish: func(_ context.Context, _, _ string, reviewed previewbroker.Offer) (previewbroker.Offer, error) {
			published++
			return reviewed, nil
		},
	}
	d.openTools()
	key := func(k tcell.Key, r rune) {
		t.Helper()
		if err := d.handleEvent(t.Context(), tcell.NewEventKey(k, r, tcell.ModNone)); err != nil {
			t.Fatal(err)
		}
	}
	p := d.tools
	p.index = slices.IndexFunc(p.items, func(tool app.Tool) bool { return tool.ID == shareTool })
	if p.index < 0 {
		t.Fatal("missing share intent")
	}
	key(tcell.KeyEnter, 0)
	if reviews != 0 || published != 0 || p.values[app.Service] != "web" {
		t.Fatal("premature request")
	}
	key(tcell.KeyEnter, 0)
	d.finishTool(<-d.toolDone)
	if !p.confirm || p.intent == nil || !strings.Contains(p.form.Confirm, offer.Target) || published != 0 {
		t.Fatal(p)
	}
	key(tcell.KeyEscape, 0)
	if p.intent != nil || p.confirm || published != 0 {
		t.Fatal("cancellation ignored")
	}
	key(tcell.KeyEnter, 0)
	d.finishTool(<-d.toolDone)
	enabled = false
	key(tcell.KeyRune, 'y')
	d.finishTool(<-d.toolDone)
	if p.resultErr == nil || published != 0 {
		t.Fatal("revoked offer accepted")
	}
	enabled = true
	key(tcell.KeyEscape, 0)
	key(tcell.KeyEnter, 0)
	key(tcell.KeyEnter, 0)
	d.finishTool(<-d.toolDone)
	key(tcell.KeyRune, 'y')
	d.finishTool(<-d.toolDone)
	if published != 1 || p.resultErr != nil || !slices.Contains(p.result, "Published "+offer.URL) {
		t.Fatal(p)
	}
	if err := os.WriteFile(d.w.File, []byte("skaffold: {catalog: {file: skaffold.yaml}}"), 0600); err != nil {
		t.Fatal(err)
	}
	d.openTools()
	if slices.ContainsFunc(d.tools.items, func(tool app.Tool) bool { return tool.ID == shareTool }) {
		t.Fatal("sharing offered for a standalone Skaffold configuration")
	}
}

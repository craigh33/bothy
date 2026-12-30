package tui

import (
	"os"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"

	"github.com/craigh33/bothy/internal/app/sharing"
)

func TestReviewPreview(t *testing.T) {
	d := switchDashboard(t)
	data := "projects: {web: {image: nginx, preview: {url: https://team.invalid, owner: team, audience: developers}}}"
	if err := os.WriteFile(d.w.File, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	key := func(k tcell.Key, r rune) {
		t.Helper()
		if err := d.handleEvent(t.Context(), tcell.NewEventKey(k, r, tcell.ModNone)); err != nil {
			t.Fatal(err)
		}
	}
	key(tcell.KeyRune, 'o')
	if d.tools == nil || !d.tools.confirm ||
		strings.Contains(d.tools.form.Confirm, sharing.ShareUnavailable) == sharing.Platform().Enabled() ||
		!strings.Contains(d.tools.form.Confirm, "developers") {
		t.Fatal(d.tools)
	}
	key(tcell.KeyEscape, 0)
	if d.tools != nil || d.toolDone != nil {
		t.Fatal("cancel started a browser")
	}
	key(tcell.KeyRune, 'o')
	if err := os.WriteFile(d.w.File, []byte("projects: {web: {image: nginx}}"), 0600); err != nil {
		t.Fatal(err)
	}
	key(tcell.KeyRune, 'y')
	if d.toolDone == nil {
		t.Fatal("missing confirmation result")
	}
	d.finishTool(<-d.toolDone)
	if !strings.Contains(d.actionError, "changed or expired") {
		t.Fatal(d.actionError)
	}
}

package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPreviewUnchanged(t *testing.T) {
	file := filepath.Join(t.TempDir(), "bothy.yaml")
	data := "projects: {api: {image: nginx, preview: {url: https://preview.invalid, owner: user, audience: Everyone, expiresAt: '2027-01-01T00:00:00Z'}}}"
	if err := os.WriteFile(file, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	p, err := ReadPreview(file, "api")
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	before := deadline.Add(-time.Second)
	actions := PreviewActionsFor(p, before)
	if !actions.Open || actions.Share != PlatformPreviews().Enabled() || !PreviewUnchanged(file, "api", p, before) ||
		PreviewUnchanged(file, "api", p, deadline) {
		t.Fatal(actions)
	}
	p.Owner = "other"
	if PreviewUnchanged(file, "api", p, before) {
		t.Fatal("owner changed")
	}
}

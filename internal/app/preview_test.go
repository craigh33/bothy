package app

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/craigh33/bothy/internal/app/sharing"
)

func TestPreview(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "bothy.yaml")
	config := "projects: {api: {image: nginx, preview: {url: https://preview.invalid/shop, revision: abc42, expiresAt: '2020-01-01T00:00:00Z'}}}"
	if err := os.WriteFile(file, []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	w, err := Project(t.TempDir(), file, "")
	if err != nil {
		t.Fatal(err)
	}
	snap := Inspect(t.Context(), w, "api", Overview)
	p := snap.Preview("api")
	if p.URL == "" || snap.Preview("other").URL != "" ||
		!slices.Contains(sharing.Lines(p, time.Now(), fmt.Sprintf), "Expires  2020-01-01T00:00:00Z · Expired") {
		t.Fatal(snap)
	}
	tool, err := Prepare(w, "preview", map[string]string{Service: "api"})
	if err != nil || !slices.Equal(tool.args, []string{"preview", "-f", w.File, "api"}) {
		t.Fatal(tool.args, err)
	}
	if _, err := Prepare(w, "preview", map[string]string{Service: "other"}); err == nil {
		t.Fatal("unconfigured service")
	}
}

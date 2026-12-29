package tools

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/workspace"
)

func TestProjectPreview(t *testing.T) {
	dir := t.TempDir()
	w := workspace.Workspace{}
	tool := app.SearchTools(Catalog(w, ""), app.Init)[0]
	plan, err := Prepare(w, tool, map[string]string{directory: dir, "addons": "redis", "connect": "redis"})
	if err != nil {
		t.Fatal(err)
	}
	preview, err := ProjectPreview(plan)
	if err != nil || !strings.Contains(preview, "No Dockerfile found.") {
		t.Fatal(preview, err)
	}
	for _, detail := range []string{plan.Confirmation(), "Add-ons   redis", "Connect   redis"} {
		if !strings.Contains(preview, detail) {
			t.Errorf("missing %s in %s", detail, preview)
		}
	}
	file := filepath.Join(dir, "bothy.yaml")
	if err := os.WriteFile(file, []byte("existing"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := ProjectPreview(plan); err == nil || !strings.Contains(err.Error(), file) {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(file); err != nil || string(data) != "existing" {
		t.Fatal(err, string(data))
	}
}

//go:build integration

package integration

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/workspace"
)

func TestComposeReview(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "bothy")
	runKind(t, "../..", "go", "build", "-o", bin, "./cmd")
	home := filepath.Join(t.TempDir(), "runtime")
	t.Setenv("BOTHY_HOME", home)
	t.Setenv("PATH", t.TempDir())
	ids := map[string]bool{}
	for range 2 {
		dir := t.TempDir()
		if err := os.CopyFS(dir, os.DirFS("../../examples/compose")); err != nil {
			t.Fatal(err)
		}
		for _, env := range []string{"default", "review"} {
			out := runKind(t, dir, bin, "plan", "--profile", "tools", "-e", env, "--json")
			var plan workspace.LaunchPlan
			if err := json.Unmarshal(
				[]byte(out),
				&plan,
			); err != nil || plan.Compose == nil || ids[plan.Compose.Project] || plan.Environment != env || len(plan.Services) != 3 ||
				!plan.Services[1].Enabled {
				t.Fatal(out, err)
			}
			ids[plan.Compose.Project] = true
		}
	}
	if _, err := os.Stat(home); !os.IsNotExist(err) {
		t.Fatal("offline preview created workspace data")
	}
	w, err := app.Project(home, "../../examples/compose", "")
	if err != nil {
		t.Fatal(err)
	}
	plan, err := app.Prepare(w, "plan", map[string]string{"profile": "tools"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = (app.Client{Home: home, Binary: bin}).Run(t.Context(), plan, app.RunOptions{}); err != nil {
		t.Fatal(err)
	}
}

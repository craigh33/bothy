package workspace

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/project/config"
	"github.com/craigh33/bothy/tests/mocks"
)

func TestMongoDB(t *testing.T) {
	w, _ := launchWorkspace(t)
	const spec = "projects: {worker: {image: example, connect: [mongodb]}, web: {image: nginx}}"
	if err := os.WriteFile(w.File, []byte(spec), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Open("", "", false); err != nil {
		t.Fatal(err)
	}
	opt := config.Options{File: w.File}
	remote := cluster.Options{Context: "team-dev"}
	plan, err := Preview(w.Home, "", "", opt, remote)
	if err != nil || !slices.Equal(plan.Addons, []string{"mongodb"}) ||
		!strings.Contains(strings.Join(plan.Blockers, " "), "Bothy-managed local cluster") {
		t.Fatal(plan, err)
	}
	w.Commands = &mocks.MockRunner{}
	if err = w.SelectRuntime(remote); err != nil {
		t.Fatal(err)
	}
	if err = w.Launch("up", opt, false); err == nil || !strings.Contains(err.Error(), "Bothy-managed local cluster") {
		t.Fatal("contacted a team cluster", err)
	}
	if err = w.SetServices([]string{"worker"}, "disable"); err != nil {
		t.Fatal(err)
	}
	plan, err = Preview(w.Home, "", "", opt, remote)
	if err != nil || len(plan.Addons) > 0 || len(plan.Blockers) > 0 {
		t.Fatal(plan, err)
	}
}

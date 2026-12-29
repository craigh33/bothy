//go:build integration

package integration

import (
	"encoding/json"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/config"
	"github.com/craigh33/bothy/internal/workspace"
)

func TestExternalWorkloads(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "bothy")
	runKind(t, "../..", "go", "build", "-o", bin, "./cmd")
	t.Setenv("BOTHY_HOME", t.TempDir())
	t.Setenv("PATH", t.TempDir())
	const dir = "../../examples/ownership"
	var plan workspace.LaunchPlan
	if err := json.Unmarshal([]byte(runKind(t, dir, bin, "plan", "--json")), &plan); err != nil {
		t.Fatal(err)
	}
	if plan.External["worker"].Owner != config.OwnerSkaffold ||
		plan.External["payments"].Owner != config.OwnerLinked {
		t.Fatal(plan.External)
	}
	for _, args := range [][]string{
		{"dev", "worker"}, {"disable", "web", "payments"}, {"enable", "worker"},
		{"use", "local", "payments"}, {"logs", "payments"}, {"restart", "worker"}, {"shell", "payments"},
	} {
		cmd := exec.Command(bin, args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err == nil || !strings.Contains(string(out), "owned by") {
			t.Fatalf("%v: %s, %v", args, out, err)
		}
	}
	var rows []workspace.ServiceSelection
	if err := json.Unmarshal([]byte(runKind(t, dir, bin, "services", "--json")), &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 || rows[1].Name != "web" || !rows[1].Enabled || rows[1].Owner != config.OwnerBothy {
		t.Fatalf("failed switch changed the managed workload: %+v", rows)
	}
}

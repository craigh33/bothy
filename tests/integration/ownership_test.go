//go:build integration

package integration

import (
	"encoding/json"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/project/config"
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

func TestLinkedEndpoint(t *testing.T) {
	file, err := filepath.Abs("../../examples/linked/bothy.yaml")
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(t.TempDir(), "bothy")
	runKind(t, "../..", "go", "build", "-o", bin, "./cmd")
	t.Setenv("BOTHY_HOME", t.TempDir())
	t.Setenv("PATH", t.TempDir())
	data := runKind(t, filepath.Dir(file), bin, "plan", "--json")
	var plan workspace.LaunchPlan
	if err = json.Unmarshal([]byte(data), &plan); err != nil {
		t.Fatal(err)
	}
	if len(plan.Endpoints) != 1 || plan.Endpoints[0] != "api PAYMENTS_URL via billing" ||
		len(plan.SecretRefs) != 1 || plan.SecretRefs[0] != "payments-client/token" ||
		strings.Contains(data, "payments.dev.example.com") || len(plan.Addons) != 0 {
		t.Fatal(data)
	}
	cfg, err := config.Read(file, false)
	if err != nil {
		t.Fatal(err)
	}
	if err = cfg.Resolve(config.Options{File: file}); err != nil {
		t.Fatal(err)
	}
	env, err := json.Marshal(cfg.Projects["api"].Container["env"])
	if err != nil || !strings.Contains(string(env), "https://payments.dev.example.com/health") ||
		!strings.Contains(string(env), "payments-client") || !strings.Contains(string(env), "secretKeyRef") {
		t.Fatal("missing team endpoint or credential reference", err)
	}
}

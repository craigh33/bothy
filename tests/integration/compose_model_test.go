//go:build integration

package integration

import (
	"bytes"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/craigh33/bothy/internal/deploy/compose"
	"github.com/craigh33/bothy/internal/host/command"
	"github.com/craigh33/bothy/internal/project/checkout"
	"github.com/craigh33/bothy/internal/project/config"
)

func TestComposeModel(t *testing.T) {
	if exec.Command("docker", "compose", "version").Run() != nil {
		t.Skip("Compose CLI unavailable")
	}
	e := compose.Engine{Runner: command.Executor{}}
	dir, err := filepath.Abs("../../examples/compose")
	if err != nil {
		t.Fatal(err)
	}
	s := compose.Spec{
		Files: []string{"compose.yaml", "compose.dev.yaml"},
		Links: map[string][]compose.Link{
			"cache": {{Alias: "payments", Variable: "PAYMENTS_URL", URL: "https://team.example.com"}},
		},
	}
	for _, profile := range []string{"", "tools"} {
		p, err := s.Preview(dir, "fixture", profile)
		if err != nil {
			t.Fatal(err)
		}
		data, err := e.Resolve(t.Context(), dir, s, p, "test")
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Count(data, []byte("https://team.example.com")) != 1 {
			t.Fatal("unexpected team endpoint count")
		}
		args := []string{"compose", "--project-name", p.Project, "-f", "-"}
		if profile != "" {
			args = append(args, "--profile", profile)
		}
		cmd := exec.Command("docker", append(args, "config", "--services")...)
		cmd.Stdin = bytes.NewReader(data)
		services, err := cmd.CombinedOutput()
		if err != nil || !bytes.Contains(services, []byte("cache")) ||
			bytes.Contains(services, []byte("inspect")) != (profile != "") {
			t.Fatal(string(services), err)
		}
	}
}

func TestFunctionModel(t *testing.T) {
	if exec.Command("docker", "compose", "version").Run() != nil {
		t.Skip("Compose CLI unavailable")
	}
	dir, err := filepath.Abs("../../examples/function")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Read(filepath.Join(dir, checkout.DefaultFile), false)
	if err != nil {
		t.Fatal(err)
	}
	engine := compose.Engine{Runner: command.Executor{}}
	for _, profile := range []string{"", "lambda"} {
		p, err := cfg.Compose.Preview(dir, "fixture", profile)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = engine.Resolve(t.Context(), dir, *cfg.Compose, p, "test"); err != nil {
			t.Fatal(err)
		}
	}
}

func TestQueueModel(t *testing.T) {
	if exec.Command("docker", "compose", "version").Run() != nil {
		t.Skip("Compose CLI unavailable")
	}
	dir, err := filepath.Abs("../../examples/function")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Read(filepath.Join(dir, ".bothy", "queues.yaml"), false)
	if err != nil {
		t.Fatal(err)
	}
	engine := compose.Engine{Runner: command.Executor{}}
	plan, err := cfg.Compose.Preview(dir, "fixture", "")
	if err != nil || len(plan.Services) != 6 || len(plan.Findings) > 0 {
		t.Fatal(plan, err)
	}
	cfg.Compose.AzureKey = []byte("local-test")
	resolved, err := engine.Resolve(t.Context(), dir, *cfg.Compose, plan, "test")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(
		"docker",
		"compose",
		"--project-name",
		plan.Project,
		"--profile",
		"lambda",
		"--file",
		"-",
		"config",
		"--services",
	)
	cmd.Stdin = bytes.NewReader(resolved)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatal(string(out), err)
	}
	for _, svc := range plan.Services {
		if !bytes.Contains(out, []byte(svc.Name)) {
			t.Error("missing service", svc.Name)
		}
	}
}

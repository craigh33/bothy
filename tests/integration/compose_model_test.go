//go:build integration

package integration

import (
	"bytes"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/craigh33/bothy/internal/command"
	"github.com/craigh33/bothy/internal/compose"
	"github.com/craigh33/bothy/internal/config"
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
	cfg, err := config.Read(filepath.Join(dir, config.ProjectFile), false)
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

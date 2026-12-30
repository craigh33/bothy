//go:build integration

package integration

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/craigh33/bothy/internal/deploy/skaffold"
)

func TestTeamPreview(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "bothy")
	runKind(t, "../..", "go", "build", "-o", bin, "./cmd")
	home := filepath.Join(t.TempDir(), "unused")
	t.Setenv("BOTHY_HOME", home)
	t.Setenv("PATH", t.TempDir())
	const dir = "../../examples/team-skaffold"
	data := runKind(t, dir, bin, "skaffold", "plan", "catalog", "--json")
	var plan skaffold.Plan
	if err := json.Unmarshal(
		[]byte(data),
		&plan,
	); err != nil || plan.Name != "catalog" || len(plan.Hooks) != 1 ||
		len(plan.Dependencies) != 1 {
		t.Fatal(data, err)
	}
	for _, args := range [][]string{
		{"dev", "catalog", "--agent"},
		{"plan", "catalog-build", "--allow-build"},
		{"dev", "catalog-build", "--context", shopContext, "--kubeconfig", "missing", "--allow-build", "--agent"},
		{"run", "catalog-build", "--context", shopContext, "--kubeconfig", "missing", "--allow-hooks"},
		{"run", "catalog"},
		{"run", "catalog", "--context", "other", "--kubeconfig", "missing", "--allow-hooks"},
		{"run", "catalog", "--context", "kind-bothy-local", "--kubeconfig", "missing"},
		{"plan", "catalog", "-w", "other"},
		{"plan", "missing"},
	} {
		cmd := exec.Command(bin, append([]string{"skaffold"}, args...)...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err == nil || bytes.Contains(out, []byte("executable file")) {
			t.Fatalf("unexpected invocation %v: %s", args, out)
		}
	}
	data = runKind(t, dir, bin, "skaffold", "plan", "catalog-build", "--json")
	var buildPlan skaffold.Plan
	if err := json.Unmarshal([]byte(data), &buildPlan); err != nil || len(buildPlan.Builds) != 1 ||
		buildPlan.Builds[0].Image != "team-catalog" || !strings.Contains(data, `"push":false`) {
		t.Fatal(data, err)
	}
	if _, err := os.Stat(home); !os.IsNotExist(err) {
		t.Fatal("preview or rejected launch created state")
	}
}

func TestTeamBuildPaths(t *testing.T) {
	if _, err := exec.LookPath("skaffold"); err != nil {
		t.Skip("requires Skaffold")
	}
	dir, err := filepath.Abs("../../examples/team-skaffold")
	if err != nil {
		t.Fatal(err)
	}
	// Keep the config copy outside the source tree, as in a live session.
	session := t.TempDir()
	t.Setenv("HOME", session)
	t.Setenv("KUBECONFIG", filepath.Join(session, "empty"))
	t.Setenv("DOCKER_HOST", "unix://"+filepath.Join(session, "no-engine"))
	raw, err := os.ReadFile(filepath.Join(dir, "local.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	frozen := filepath.Join(session, "skaffold.yaml")
	if err = os.WriteFile(frozen, raw, 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "skaffold", "diagnose", "--yaml-only", "--filename", frozen,
		"--module", "catalog", "--profile-auto-activation=false", "--update-check=false")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	var rendered struct {
		Build struct {
			Artifacts []struct {
				Image, Context string
				Docker         struct{ Dockerfile string }
			}
			Local struct{ Push *bool }
		}
		Manifests struct {
			Raw []string `yaml:"rawYaml"`
		}
	}
	if err = yaml.Unmarshal(out, &rendered); err != nil || len(rendered.Build.Artifacts) != 1 ||
		rendered.Build.Local.Push == nil || *rendered.Build.Local.Push {
		t.Fatal(string(out), err)
	}
	a := rendered.Build.Artifacts[0]
	if a.Context != filepath.Join(dir, "site") || a.Docker.Dockerfile != "Dockerfile" || a.Image != "team-catalog" ||
		!slices.Equal(
			rendered.Manifests.Raw,
			[]string{filepath.Join(dir, "network.yaml"), filepath.Join(dir, "local-web.yaml")},
		) {
		t.Fatal("Skaffold resolved unexpected source inputs", string(out))
	}
}

func (k kindSuite) team(t *testing.T) {
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(filepath.Join(k.root, "examples/team-skaffold"))); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(os.Getenv("BOTHY_HOME"), "clusters", shopContext+".kubeconfig")
	t.Setenv("BOTHY_HOME", t.TempDir())
	t.Setenv("KUBECONFIG", file)
	flags := []string{"catalog", "--context", shopContext, "--kubeconfig", file, "--allow-hooks"}
	runKind(t, dir, "kubectl", "--context", shopContext, "create", "namespace", "team-catalog")
	t.Cleanup(func() {
		runKind(t, dir, "kubectl", "--context", shopContext, "delete", "namespace", "team-catalog", "--wait=false")
	})
	runKind(t, dir, append([]string{k.binary, "skaffold", "run"}, flags...)...)
	runKind(
		t,
		dir,
		"kubectl",
		"--context",
		shopContext,
		"-n",
		"team-catalog",
		"rollout",
		"status",
		"deployment/catalog",
		"--timeout=60s",
	)
	runKind(t, dir, append([]string{k.binary, "skaffold", "delete"}, flags...)...)
	empty := func() {
		t.Helper()
		remaining := runKind(
			t,
			dir,
			"kubectl",
			"--context",
			shopContext,
			"-n",
			"team-catalog",
			"get",
			"service/catalog",
			"deployment/catalog",
			"--ignore-not-found",
			"-o",
			"name",
		)
		if strings.TrimSpace(remaining) != "" {
			t.Fatal("team resources survived cleanup", remaining)
		}
	}
	empty()
	t.Run("watch", func(t *testing.T) {
		log, done := k.startWatch(t, dir, append([]string{"skaffold", "dev"}, flags...)...)
		offset := waitForWatch(t, log, done, "Watching for changes", 0)
		k.checkCatalog(t, "Bothy team catalog")
		manifest := filepath.Join(dir, "web.yaml")
		b, err := os.ReadFile(manifest)
		if err != nil {
			t.Fatal(err)
		}
		b = bytes.ReplaceAll(b, []byte("Bothy team catalog"), []byte("Updated team catalog"))
		if err = os.WriteFile(manifest, b, 0600); err != nil {
			t.Fatal(err)
		}
		waitForWatch(t, log, done, "Watching for changes", offset)
		k.checkCatalog(t, "Updated team catalog")
	})
	empty()
	build := []string{"catalog-build", "--context", shopContext, "--kubeconfig", file}
	live := append(slices.Clone(build), "--allow-build")
	runKind(t, dir, append([]string{k.binary, "skaffold", "run"}, live...)...)
	body := runKind(t, dir, "kubectl", "--context", shopContext, "-n", "team-catalog",
		"exec", "deployment/catalog", "--", "cat", "/tmp/index.html")
	if strings.TrimSpace(body) != "Local team catalog" {
		t.Fatal("did not deploy the locally built catalog", body)
	}
	runKind(t, dir, append([]string{k.binary, "skaffold", "delete"}, build...)...)
	empty()
	t.Run("rebuild", func(t *testing.T) {
		log, done := k.startWatch(t, dir, append([]string{"skaffold", "dev"}, live...)...)
		offset := waitForWatch(t, log, done, "Watching for changes", 0)
		k.checkCatalog(t, "Local team catalog")
		if err := os.WriteFile(filepath.Join(dir, "site/index.html"), []byte("Rebuilt catalog"), 0600); err != nil {
			t.Fatal(err)
		}
		waitForWatch(t, log, done, "Watching for changes", offset)
		k.checkCatalog(t, "Rebuilt catalog")
	})
	empty()
}

func (k kindSuite) checkCatalog(t *testing.T, expected string) {
	t.Helper()
	for range 30 {
		resp, err := k.client.Get("http://127.0.0.1:18080/")
		if err == nil {
			body, readErr := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if readErr == nil && strings.TrimSpace(string(body)) == expected {
				return
			}
		}
		time.Sleep(time.Second)
	}
	t.Fatal("Skaffold forward did not serve", expected)
}

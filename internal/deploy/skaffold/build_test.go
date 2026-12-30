package skaffold

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/tests/mocks"
)

func buildExample(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = os.CopyFS(dir, os.DirFS("../../../examples/team-skaffold")); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, "bothy.yaml")
}

func TestBuildPreview(t *testing.T) {
	file := buildExample(t)
	p, err := Preview(file, "catalog-build")
	want := Build{Image: "team-catalog", Context: "site", Dockerfile: "Dockerfile", Module: "catalog"}
	if err != nil || !slices.Equal(p.Builds, []Build{want}) || len(p.Hooks) != 0 {
		t.Fatal(p.Builds, err)
	}
	if err = os.WriteFile(filepath.Join(p.dir, "site/Dockerfile"), []byte("FROM scratch\n"), 0600); err != nil {
		t.Fatal(err)
	}
	changed, err := Preview(file, "catalog-build")
	if err != nil || changed.digest == p.digest {
		t.Fatal("Dockerfile change missing from the reviewed scope", err)
	}
	if err = os.Symlink(t.TempDir(), filepath.Join(p.dir, "site/nested")); err != nil {
		t.Fatal(err)
	}
	if _, err = Preview(file, "catalog-build"); err == nil {
		t.Fatal("accepted context containing a symlink")
	}
	if plain, err := Preview(file, "catalog"); err != nil || len(plain.Builds) != 0 {
		t.Fatal("unselected pipeline affected deploy-only plan", err)
	}
}

func TestInvalidBuild(t *testing.T) {
	for _, tc := range []struct{ from, to string }{
		{"push: false", "push: true"},
		{"local: {push: false}", "local: {}"},
		{"inputDigest: {}", "envTemplate: {template: remote}"},
		{"context: site", "context: ."},
		{"context: site", "context: ../site"},
		{"context: site", "context: https://example.org/site"},
		{"dockerfile: Dockerfile", "dockerfile: /tmp/Dockerfile"},
		{"dockerfile: Dockerfile", "dockerfile: ../web.yaml"},
		{"dockerfile: Dockerfile", "dockerfile: missing"},
		{"dockerfile: Dockerfile", "dockerfile: Dockerfile, buildArgs: {PRIVATE: token}"},
		{"docker: {dockerfile: Dockerfile}", "custom: {buildCommand: something}"},
		{"image: team-catalog", "image: registry.example.org/team-catalog"},
		{"artifacts:", "artifacts:\n    - {image: team-catalog, context: site, docker: {}}"},
		{"kind-bothy-local", "shared"},
	} {
		t.Run(tc.to, func(t *testing.T) {
			file := buildExample(t)
			changed := filepath.Join(filepath.Dir(file), "local.yaml")
			if tc.from == "kind-bothy-local" {
				changed = file
			}
			data, err := os.ReadFile(changed)
			if err != nil || !strings.Contains(string(data), tc.from) {
				t.Fatal("fixture changed", err)
			}
			if err = os.WriteFile(changed, []byte(strings.ReplaceAll(string(data), tc.from, tc.to)), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := Preview(file, "catalog-build"); err == nil {
				t.Fatal("accepted unsupported build")
			}
		})
	}
}

func TestBuildTarget(t *testing.T) {
	for _, key := range []string{"DOCKER_HOST", "DOCKER_CONTEXT", "BUILDKIT_HOST", "BUILDX_BUILDER", "KIND_EXPERIMENTAL_PROVIDER"} {
		t.Setenv(key, "")
	}
	p, err := Preview(buildExample(t), "catalog-build")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	opt := cluster.Options{Context: p.Context, Kubeconfig: filepath.Join(dir, "trusted")}
	if err = os.WriteFile(opt.Kubeconfig, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	local := "kind-bothy-local|https://127.0.0.1:55731|"
	server, socket := local, "unix:///var/run/docker.sock"
	runner := &mocks.MockRunner{
		OutputFunc: func(cmd *exec.Cmd) (string, error) {
			switch {
			case cmd.Args[0] == "docker":
				return socket, nil
			case slices.Contains(cmd.Args, "--minify"):
				return server, nil
			default:
				return "", nil
			}
		},
		RunFunc: func(cmd *exec.Cmd) error {
			if cmd.Dir != p.dir || cmd.Args[0] != "skaffold" || !slices.Contains(cmd.Args, "--config") {
				t.Fatal(cmd.Dir, cmd.Args)
			}
			return nil
		},
	}
	for _, action := range []string{"run", "dev"} {
		if err = p.Execute(t.Context(), runner, dir, action, opt, Permissions{Hooks: true}); err == nil ||
			len(runner.OutputCalls()) != 0 {
			t.Fatal("missing build consent must fail before tool access")
		}
	}
	run := func() error { return p.Execute(t.Context(), runner, dir, "run", opt, Permissions{Build: true}) }
	for _, server = range []string{"kind-other|https://127.0.0.1|", "kind-bothy-local|https://remote|", local + "http://proxy"} {
		if run() == nil {
			t.Fatal("accepted non-local target")
		}
	}
	server = local
	socket = "ssh://remote"
	if run() == nil || len(runner.RunCalls()) != 0 {
		t.Fatal("accepted a remote Docker engine")
	}
	socket = "unix:///var/run/docker.sock"
	if err = run(); err != nil {
		t.Fatal(err)
	}
	if err = p.Execute(t.Context(), runner, dir, "delete", opt, Permissions{}); err != nil {
		t.Fatal("cleanup required build consent", err)
	}
}

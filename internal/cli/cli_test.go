package cli

import (
	"errors"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/deploy/helm"
	"github.com/craigh33/bothy/internal/host/store"
	"github.com/craigh33/bothy/internal/project/checkout"
	"github.com/craigh33/bothy/internal/project/config"
	"github.com/craigh33/bothy/internal/workspace"
	"github.com/craigh33/bothy/tests/mocks"
)

func TestRun(t *testing.T) {
	var app App
	if err := app.Run([]string{"_make"}); err == nil || !strings.Contains(err.Error(), "unknown command") {
		t.Fatalf("checkout command exposed by CLI: %v", err)
	}
}

type initCase struct {
	name, dockerfile, project string
	port                      int
}

func (tc initCase) run(t *testing.T) {
	var app App
	chdirTemp(t)
	var err error
	if tc.dockerfile != "" {
		if err = os.MkdirAll(filepath.Dir(tc.dockerfile), 0700); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(tc.dockerfile, []byte("FROM scratch\nEXPOSE 8080/tcp\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", t.TempDir())
	if err = app.Run([]string{"init"}); err != nil {
		t.Fatal(err)
	}
	if err = app.Run([]string{"init"}); err == nil {
		t.Fatal("overwrote existing config")
	}
	c, err := config.Read(checkout.DefaultFile, false)
	if err != nil {
		t.Fatal(err)
	}
	p := c.Projects[tc.project]
	if p == nil || p.Port == nil || *p.Port != tc.port {
		t.Fatalf("project: %+v", p)
	}
	t.Setenv("BOTHY_HOME", t.TempDir())
	if err = app.Run([]string{"use", "local", tc.project}); err != nil {
		t.Fatal(err)
	}
	if err = app.Run([]string{"use", "default", tc.project}); err != nil {
		t.Fatal(err)
	}
	if err = app.Run([]string{"discover"}); err != nil {
		t.Fatal(err)
	}
}

func TestInit(t *testing.T) {
	for _, tc := range []initCase{
		{"empty", "", "web", 80}, {"root", "Dockerfile", "app", 8080}, {"subdir", "my_service/Dockerfile", "my-service", 8080},
	} {
		t.Run(tc.name, tc.run)
	}
}

func chdirTemp(t *testing.T) {
	t.Helper()
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chdir(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(cwd); err != nil {
			t.Error(err)
		}
	})
}

func TestEnvironment(t *testing.T) {
	var app App
	home := t.TempDir()
	t.Setenv("BOTHY_HOME", home)
	file := filepath.Join(t.TempDir(), "bothy.yaml")
	if err := os.WriteFile(file, []byte("name: shop\nprojects: {web: {image: nginx}}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"use", "local", "web", "-f", file},
		{"use", "published", "web", "-e", "preview", "-f", file},
		{"use", "local", "web", "-e", "default", "-f", file},
	} {
		if err := app.Run(args); err != nil {
			t.Fatal(err)
		}
	}
	list, err := workspace.List(home)
	if err != nil || list.Unreadable != nil || len(list.States) != 2 {
		t.Fatal(list, err)
	}
	for _, st := range list.States {
		if want := map[string]string{"": "local", "preview": "published"}[st.Environment]; want == "" ||
			st.Sources["web"] != want {
			t.Fatal(st.Sources)
		}
	}
	for _, args := range [][]string{
		{"ports", "-e", "../shop"}, {"ports", "-e", "abcdef123456"}, {"ports", "-e", ""},
		{"ports", "-e", "preview", "-w", "shop"}, {"ports", "-f", file, "-w", "shop"},
	} {
		if err := app.Run(
			args,
		); err == nil ||
			(!strings.Contains(err.Error(), "environment") && !strings.Contains(err.Error(), "--workspace")) {
			t.Fatal(args, err)
		}
	}
}

func TestUseHelmSources(t *testing.T) {
	var app App
	home := t.TempDir()
	t.Setenv("BOTHY_HOME", home)
	file := filepath.Join(t.TempDir(), "bothy.yaml")
	const projects = `projects:
  web: {context: ./site, build: false, helm: {chart: ./chart}}
  api: {helm: {chart: oci://registry.example.test/charts/api, version: 1.2.3}}
`
	if err := os.WriteFile(file, []byte(projects), 0600); err != nil {
		t.Fatal(err)
	}
	file, err := filepath.EvalSymlinks(file)
	if err != nil {
		t.Fatal(err)
	}
	w := workspace.Workspace{Home: home, File: file}
	for _, tc := range []struct {
		args    []string
		wantErr string
		sources map[string]string
	}{
		{[]string{"published", "web"}, "", map[string]string{"web": "published"}},
		{[]string{"local", "web", "api"}, "api: chart has no local build, set context", map[string]string{"web": "published"}},
		{[]string{"local", "web"}, "", map[string]string{"web": "local"}},
		{[]string{"published", "api"}, "", map[string]string{"web": "local", "api": "published"}},
		{[]string{"default", "api"}, "", map[string]string{"web": "local"}},
	} {
		args := append([]string{"use", "-f", file}, tc.args...)
		err = app.Run(args)
		if (err == nil) != (tc.wantErr == "") || err != nil && !strings.Contains(err.Error(), tc.wantErr) {
			t.Fatalf("%v: %v", args, err)
		}
		if _, err = w.Open("", "", false); err != nil {
			t.Fatal(err)
		}
		if !maps.Equal(w.State.Sources, tc.sources) {
			t.Fatalf("%v saved %v, want %v", args, w.State.Sources, tc.sources)
		}
	}
	lock, err := w.Open("", "", true)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	err = app.Run([]string{"use", "-f", file, "published", "web"})
	if err == nil || !strings.Contains(err.Error(), "stop the current launch or watch first") {
		t.Fatal("expected use to respect the launch lock", err)
	}
}

func TestInitAddons(t *testing.T) {
	var app App
	chdirTemp(t)
	for _, choice := range []string{"unknown", "mysql,mysql"} {
		if err := app.Run([]string{"init", "--addons", choice}); err == nil {
			t.Fatal(choice)
		}
		if _, err := os.Stat(checkout.DefaultFile); !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile("compose.yaml", []byte("services: {mysql: {image: mysql}}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := app.Run([]string{"init", "--compose", "compose.yaml", "--addons", "mysql"}); err == nil {
		t.Fatal("duplicate service")
	}
	if err := app.Run(
		[]string{"init", "--addons", "mysql,rabbitmq", "--addons", "kafka,postgis"},
	); err != nil {
		t.Fatal(err)
	}
	c, err := config.Read(checkout.DefaultFile, false)
	if err != nil || len(c.Addons) != 4 {
		t.Fatal(c, err)
	}
	if err = c.Resolve(config.Options{File: checkout.DefaultFile}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"mysql", "rabbitmq", "kafka", "postgis"} {
		if !strings.Contains(c.Addons[name].Image, "@sha256:") {
			t.Fatal(c.Addons[name])
		}
	}
}

func TestInitConnect(t *testing.T) {
	var app App
	chdirTemp(t)
	var err error
	for _, services := range []string{"{web: {image: web}, api: {image: api}}", "{api: {image: api, environment: {PGHOST: remote}}}"} {
		if err = os.WriteFile("compose.yaml", []byte("services: "+services), 0600); err != nil {
			t.Fatal(err)
		}
		if err = app.Run(
			[]string{"init", "--compose", "compose.yaml", "--connect", "postgres"},
		); err == nil {
			t.Fatal(services)
		}
	}
	if err = app.Run([]string{"init", "--connect", "postgres,redis", "--addons", "mailpit"}); err != nil {
		t.Fatal(err)
	}
	c, err := config.Read(checkout.DefaultFile, false)
	if err != nil || len(c.Projects["web"].Connect) != 2 || len(c.Addons) != 1 {
		t.Fatal(c, err)
	}
	if err = c.Resolve(config.Options{File: checkout.DefaultFile}); err != nil || len(c.Addons) != 3 {
		t.Fatal(c, err)
	}
}

func TestFindConfig(t *testing.T) {
	chdirTemp(t)
	if err := os.WriteFile("bothy.yaml", nil, 0600); err != nil {
		t.Fatal(err)
	}
	want, err := filepath.Abs("bothy.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Mkdir("nested", 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.Chdir("nested"); err != nil {
		t.Fatal(err)
	}
	got, err := findConfig()
	if err != nil || got != want {
		t.Fatalf("findConfig() = %q, %v, want %q", got, err, want)
	}
}

func TestWorkspaceCommands(t *testing.T) {
	t.Setenv("BOTHY_HOME", t.TempDir())
	home, err := workspace.Home()
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"KUBECONFIG", "EXPECTED_K8S_CONTEXT", "SELECTED_CLUSTER_NAME", "KIND_CLUSTER_NAME", "BOTHY_WORKSPACE", "BOTHY_CLUSTER", "BOTHY_IMAGE_BACKEND", "BOTHY_LOCAL_REGISTRY", "K8S_NAMESPACE", "BOTHY_ROOT", "DEV_SELECTION"} {
		t.Setenv(key, "")
	}
	file := filepath.Join(home, "bothy.yaml")
	if err := os.WriteFile(file, []byte("name: demo\n"), 0600); err != nil {
		t.Fatal(err)
	}
	w := workspace.Workspace{File: file, Home: home}
	if _, err := w.Open("", "", false); err != nil {
		t.Fatal(err)
	}
	state := workspace.State{
		Namespace: w.Namespace, Runtime: "kind", Cluster: "bothy-dev", Name: "demo", Path: file,
		Releases: map[string]helm.Release{"api": {Deployment: "api-web"}},
	}
	if err := store.Save(w.StatePath, state); err != nil {
		t.Fatal(err)
	}
	const events = "get events --sort-by=.metadata.creationTimestamp"
	for _, tc := range []struct{ args, want string }{
		{"logs api", "logs --tail=100 --follow deployment/api-web"},
		{"logs web --tail=4 --previous", "logs --tail=4 --previous deployment/web"},
		{"events --warnings", events + " --field-selector=type=Warning"},
		{"status --pods", "get deployments,pods"},
		{"shell api", "exec -it deployment/api-web -- sh"},
	} {
		t.Run(tc.args, func(t *testing.T) {
			failed := errors.New("kubectl failed")
			commands := &mocks.MockRunner{OutputFunc: func(cmd *exec.Cmd) (string, error) {
				if cmd.Args[1] == "config" {
					return `{"contexts":[{"name":"kind-bothy-dev","context":{"cluster":"kind-bothy-dev"}}]}`, nil
				}
				return w.Owner, nil
			}, RunFunc: func(*exec.Cmd) error { return failed }}
			app := App{Commands: commands}
			args := append(strings.Fields(tc.args), "-f", file)
			if err := app.Run(args); !errors.Is(err, failed) {
				t.Fatalf("Run(%q) = %v", args, err)
			}
			calls := commands.RunCalls()
			want := "kubectl --context kind-bothy-dev -n " + w.Namespace + " " + tc.want
			if len(calls) != 1 || strings.Join(calls[0].Cmd.Args, " ") != want {
				t.Fatalf("got %v, want %s", calls, want)
			}
		})
	}
}

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/config"
	"github.com/craigh33/bothy/internal/workspace"
)

func TestRun(t *testing.T) {
	if err := Run([]string{"_make"}, "dev"); err == nil || !strings.Contains(err.Error(), "unknown command") {
		t.Fatalf("checkout command exposed by CLI: %v", err)
	}
}

type initCase struct {
	name, dockerfile, project string
	port                      int
}

func (tc initCase) run(t *testing.T) {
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
	if err = Run([]string{"init"}, "dev"); err != nil {
		t.Fatal(err)
	}
	if err = Run([]string{"init"}, "dev"); err == nil {
		t.Fatal("overwrote existing config")
	}
	c, err := config.Read("bothy.yaml", false)
	if err != nil {
		t.Fatal(err)
	}
	p := c.Projects[tc.project]
	if p == nil || p.Port == nil || *p.Port != tc.port {
		t.Fatalf("project: %+v", p)
	}
	t.Setenv("BOTHY_HOME", t.TempDir())
	if err = Run([]string{"use", "local", tc.project}, "dev"); err != nil {
		t.Fatal(err)
	}
	if err = Run([]string{"use", "default", tc.project}, "dev"); err != nil {
		t.Fatal(err)
	}
	if err = Run([]string{"discover"}, "dev"); err != nil {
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
		if err := Run(args, "dev"); err != nil {
			t.Fatal(err)
		}
	}
	states, err := workspace.List(home)
	if err != nil || len(states) != 2 {
		t.Fatal(states, err)
	}
	for _, st := range states {
		if want := map[string]string{"": "local", "preview": "published"}[st.Environment]; want == "" ||
			st.Sources["web"] != want {
			t.Fatal(st.Sources)
		}
	}
	for _, args := range [][]string{
		{"ports", "-e", "../shop"}, {"ports", "-e", "abcdef123456"}, {"ports", "-e", ""},
		{"ports", "-e", "preview", "-w", "shop"}, {"ports", "-f", file, "-w", "shop"},
	} {
		if err := Run(
			args,
			"dev",
		); err == nil ||
			(!strings.Contains(err.Error(), "environment") && !strings.Contains(err.Error(), "--workspace")) {
			t.Fatal(args, err)
		}
	}
}

func TestInitAddons(t *testing.T) {
	chdirTemp(t)
	for _, choice := range []string{"unknown", "mysql,mysql"} {
		if err := Run([]string{"init", "--addons", choice}, "dev"); err == nil {
			t.Fatal(choice)
		}
		if _, err := os.Stat("bothy.yaml"); !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile("compose.yaml", []byte("services: {mysql: {image: mysql}}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := Run([]string{"init", "--compose", "compose.yaml", "--addons", "mysql"}, "dev"); err == nil {
		t.Fatal("duplicate service")
	}
	if err := Run([]string{"init", "--addons", "mysql,rabbitmq", "--addons", "kafka,postgis"}, "dev"); err != nil {
		t.Fatal(err)
	}
	c, err := config.Read("bothy.yaml", false)
	if err != nil || len(c.Addons) != 4 {
		t.Fatal(c, err)
	}
	if err = c.Resolve(config.Options{File: "bothy.yaml"}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"mysql", "rabbitmq", "kafka", "postgis"} {
		if !strings.Contains(c.Addons[name].Image, "@sha256:") {
			t.Fatal(c.Addons[name])
		}
	}
}

func TestInitConnect(t *testing.T) {
	chdirTemp(t)
	var err error
	for _, services := range []string{"{web: {image: web}, api: {image: api}}", "{api: {image: api, environment: {PGHOST: remote}}}"} {
		if err = os.WriteFile("compose.yaml", []byte("services: "+services), 0600); err != nil {
			t.Fatal(err)
		}
		if err = Run([]string{"init", "--compose", "compose.yaml", "--connect", "postgres"}, "dev"); err == nil {
			t.Fatal(services)
		}
	}
	if err = Run([]string{"init", "--connect", "postgres,redis", "--addons", "mailpit"}, "dev"); err != nil {
		t.Fatal(err)
	}
	c, err := config.Read("bothy.yaml", false)
	if err != nil || len(c.Projects["web"].Connect) != 2 || len(c.Addons) != 1 {
		t.Fatal(c, err)
	}
	if err = c.Resolve(config.Options{File: "bothy.yaml"}); err != nil || len(c.Addons) != 3 {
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

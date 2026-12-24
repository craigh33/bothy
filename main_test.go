package main

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/stack"
)

func TestInit(t *testing.T) {
	for _, tc := range []struct {
		name, dockerfile, project string
		port                      int
	}{
		{"empty", "", "web", 80}, {"root", "Dockerfile", "app", 8080}, {"subdir", "my_service/Dockerfile", "my-service", 8080},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cwd, err := os.Getwd()
			if err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			if err = os.Chdir(dir); err != nil {
				t.Fatal(err)
			}
			defer os.Chdir(cwd)
			if tc.dockerfile != "" {
				if err = os.MkdirAll(filepath.Dir(tc.dockerfile), 0700); err != nil {
					t.Fatal(err)
				}
				if err = os.WriteFile(tc.dockerfile, []byte("FROM scratch\nEXPOSE 8080/tcp\n"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			t.Setenv("PATH", t.TempDir())
			if err = run([]string{"init"}); err != nil {
				t.Fatal(err)
			}
			if err = run([]string{"init"}); err == nil {
				t.Fatal("overwrote existing config")
			}
			c, err := stack.Read("bothy.yaml", false)
			if err != nil {
				t.Fatal(err)
			}
			p := c.Projects[tc.project]
			if p == nil || p.Port == nil || *p.Port != tc.port {
				t.Fatalf("project: %+v", p)
			}
			t.Setenv("BOTHY_HOME", t.TempDir())
			if err = run([]string{"use", "local", tc.project}); err != nil {
				t.Fatal(err)
			}
			if err = run([]string{"use", "default", tc.project}); err != nil {
				t.Fatal(err)
			}
			if err = run([]string{"discover"}); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestCompose(t *testing.T) {
	for _, tc := range []struct {
		name, spec string
		ok         bool
	}{
		{"ports", `image: nginx, ports: ["127.0.0.1:8080:80", 9000], environment: {MODE: "yes"}`, true},
		{"commands", `image: busybox, command: ["sleep","30"], entrypoint: ["env"]`, true},
		{"build", `build: {context: ../src, dockerfile: Containerfile}`, true},
		{"volumes", "image: busybox, volumes: [data]", false},
		{"remote", "build: https://example.com/repo", false},
		{"depends", "image: nginx, depends_on: [db]", false},
		{"interpolation", "image: $REGISTRY/app", false},
		{"env", "image: nginx, environment: {DEBUG: true}", false},
		{"udp", `image: dns, ports: ["53/udp"]`, false},
		{"invalidPort", `image: dns, ports: ["0:80"]`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "compose.yaml")
			if err := os.WriteFile(path, []byte("services:\n  web: {"+tc.spec+"}\n"), 0600); err != nil {
				t.Fatal(err)
			}
			services, err := compose(path)
			if tc.ok != (err == nil) {
				t.Fatalf("unexpected result: %v, %v", services, err)
			}
			p := services["web"]
			switch tc.name {
			case "ports":
				if len(p.Ports) != 2 || p.Ports[0].Local != 8080 || p.Env["MODE"] != "yes" {
					t.Fatal(p)
				}
			case "commands":
				if p.Container["args"][1] != "30" || p.Container["command"][0] != "env" {
					t.Fatal(p)
				}
			case "build":
				if !p.Build || p.Dockerfile != "Containerfile" || !strings.HasSuffix(p.Context, "src") {
					t.Fatal(p)
				}
			}
		})
	}
}

func TestAllocate(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	busy := listener.Addr().(*net.TCPAddr).Port
	w := workspace{ports: map[string]binding{}, reserved: map[int]bool{}}
	a, err := w.allocate("web", 80, busy)
	if err != nil {
		t.Fatal(err)
	}
	b, err := w.allocate("api", 80, busy)
	if err != nil {
		t.Fatal(err)
	}
	if a == busy || b == busy || a == b {
		t.Fatalf("collision %d %d %d", a, b, busy)
	}
	if _, err = w.allocate("web", 80, busy); err == nil {
		t.Fatal("duplicate port accepted")
	}
	var old state
	if err = json.Unmarshal([]byte(fmt.Sprintf(`{"ports":{"web:80":{"requested":%d,"local":%d}}}`, busy, a)), &old); err != nil {
		t.Fatal(err)
	}
	w = workspace{state: old, ports: map[string]binding{}, reserved: map[int]bool{}}
	if port, err := w.allocate("web", 80, busy); err != nil || port != a {
		t.Fatal(port, err)
	}
}

func TestInstall(t *testing.T) {
	w := workspace{home: filepath.Join(t.TempDir(), "with spaces")}
	if err := os.MkdirAll(w.home, 0700); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := w.install(); err != nil {
			t.Fatal(err)
		}
	}
	dirs, _ := os.ReadDir(w.home)
	if len(dirs) != 1 {
		t.Fatal(dirs)
	}
	if err := filepath.WalkDir(w.Root, func(path string, entry os.DirEntry, err error) error {
		if strings.HasSuffix(path, ".py") || strings.HasSuffix(path, ".sh") {
			t.Error(path)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"skaffold.yaml", "assets/zot/config.json", "deployments/k8s/overlays/local/postgres/kustomization.yaml"} {
		if _, err := os.Stat(filepath.Join(w.Root, path)); err != nil {
			t.Error(err)
		}
	}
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
		if err := run(args); err != nil {
			t.Fatal(err)
		}
	}
	states, err := workspaces(home)
	if err != nil || len(states) != 2 {
		t.Fatal(states, err)
	}
	for _, st := range states {
		if want := map[string]string{"": "local", "preview": "published"}[st.Environment]; want == "" || st.Sources["web"] != want {
			t.Fatal(st.Sources)
		}
	}
	for _, args := range [][]string{
		{"ports", "-e", "../shop"}, {"ports", "-e", "abcdef123456"}, {"ports", "-e", ""},
		{"ports", "-e", "preview", "-w", "shop"}, {"ports", "-f", file, "-w", "shop"},
	} {
		if err := run(args); err == nil || (!strings.Contains(err.Error(), "environment") && !strings.Contains(err.Error(), "--workspace")) {
			t.Fatal(args, err)
		}
	}
}

func TestInitAddons(t *testing.T) {
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chdir(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(cwd)
	for _, choice := range []string{"unknown", "mysql,mysql"} {
		if err := run([]string{"init", "--addons", choice}); err == nil {
			t.Fatal(choice)
		}
		if _, err := os.Stat("bothy.yaml"); !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile("compose.yaml", []byte("services: {mysql: {image: mysql}}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"init", "--compose", "compose.yaml", "--addons", "mysql"}); err == nil {
		t.Fatal("duplicate service")
	}
	if err := run([]string{"init", "--addons", "mysql,rabbitmq", "--addons", "kafka,postgis"}); err != nil {
		t.Fatal(err)
	}
	c, err := stack.Read("bothy.yaml", false)
	if err != nil || len(c.Addons) != 4 {
		t.Fatal(c, err)
	}
	if err = c.Resolve(stack.Options{File: "bothy.yaml"}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"mysql", "rabbitmq", "kafka", "postgis"} {
		if !strings.Contains(c.Addons[name].Image, "@sha256:") {
			t.Fatal(c.Addons[name])
		}
	}
}

func TestInitConnect(t *testing.T) {
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chdir(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(cwd)
	for _, services := range []string{"{web: {image: web}, api: {image: api}}", "{api: {image: api, environment: {PGHOST: remote}}}"} {
		if err = os.WriteFile("compose.yaml", []byte("services: "+services), 0600); err != nil {
			t.Fatal(err)
		}
		if err = run([]string{"init", "--compose", "compose.yaml", "--connect", "postgres"}); err == nil {
			t.Fatal(services)
		}
	}
	if err = run([]string{"init", "--connect", "postgres,redis", "--addons", "mailpit"}); err != nil {
		t.Fatal(err)
	}
	c, err := stack.Read("bothy.yaml", false)
	if err != nil || len(c.Projects["web"].Connect) != 2 || len(c.Addons) != 1 {
		t.Fatal(c, err)
	}
	if err = c.Resolve(stack.Options{File: "bothy.yaml"}); err != nil || len(c.Addons) != 3 {
		t.Fatal(c, err)
	}
}

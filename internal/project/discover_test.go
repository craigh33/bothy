package project

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/project/config"
)

func TestDiscover(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "shop")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "bothy.yaml")
	t.Setenv("PATH", t.TempDir())
	api := &config.Project{Repo: "https://example.org/team/api.git", Ref: "main"}
	projects := map[string]*config.Project{"api": api}
	if err := Discover(file, projects, nil, false); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(parent, "api")
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("unexpected checkout: %v", err)
	}
	if err := Discover(file, projects, []string{"other"}, true); err == nil {
		t.Fatal("unknown service accepted")
	}
	api.Context = "../../other"
	if err := Discover(file, projects, nil, true); err == nil || !strings.Contains(err.Error(), "sibling") {
		t.Fatalf("unsafe directory: %v", err)
	}
	api.Context = ""
	for _, repo := range []string{"file:///tmp/test", "ext::cmd", "https://user:token@example.org/app", "ssh://root@host/x", "https://example.org/x?token=example"} {
		api.Repo = repo
		if err := Discover(file, projects, nil, true); err == nil || !strings.Contains(err.Error(), "URL") {
			t.Fatalf("invalid repo accepted: %v", err)
		}
	}
	api.Repo = "https://example.org/team/api.git"
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := Discover(file, projects, []string{"api"}, true); err != nil {
		t.Fatalf("existing checkout: %v", err)
	}
}

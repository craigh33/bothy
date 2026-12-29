package approval

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/workspace"
)

func TestRecords(t *testing.T) {
	db := Records{dir: filepath.Join(t.TempDir(), "approval")}
	original := Request{
		Source: Source{Repository: "repo", Config: "bothy.yaml", Revision: "first", Contents: "input"},
		Plan: workspace.LaunchPlan{
			SchemaVersion: 1, Runtime: "kind", Cluster: "bothy-local", Namespace: "bothy-first", ID: "first",
			Permissions: []string{"build project code"},
			Services:    []workspace.ServiceSelection{{Name: "api", Enabled: true, Default: true}},
		},
		StateRoot: "state",
		Commands:  []string{"up", "down"},
	}
	if review, err := db.check(original); err != nil || review.Approved {
		t.Fatal(review, err)
	}
	if err := db.Grant(original); err != nil {
		t.Fatal(err)
	}
	second := original
	second.Plan.ID, second.Plan.Namespace, second.Plan.SavedTarget = "other", "bothy-other", true
	if review, err := db.check(second); err != nil || !review.Approved {
		t.Fatal(review, err)
	}
	for name, change := range map[string]func(*Request){
		"checkout": func(req *Request) { req.Source.Repository = "unrelated" },
		"revision": func(req *Request) { req.Source.Revision = "second" },
		"hook":     func(req *Request) { req.Source.Contents = "new" },
		"target":   func(req *Request) { req.Plan.Cluster = "new" },
		"existing": func(req *Request) { req.Plan.Runtime = "kubeconfig" },
		"scope":    func(req *Request) { req.Plan.Permissions = []string{"push registry images"} },
		"switch":   func(req *Request) { req.Plan.Services = nil },
		"state":    func(req *Request) { req.StateRoot = "other" },
		"commands": func(req *Request) { req.Commands = []string{"dev"} },
	} {
		t.Run(name, func(t *testing.T) {
			next := second
			change(&next)
			review, err := db.check(next)
			if err != nil || review.Approved || review.Reason == "" {
				t.Fatal(review, err)
			}
		})
	}
	if err := db.Revoke(second.Source); err != nil {
		t.Fatal(err)
	}
	if review, err := db.check(original); err != nil || review.Approved {
		t.Fatal(review, err)
	}
}

func TestLocal(t *testing.T) {
	before, err := Local()
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"BOTHY_HOME", "HOME", "XDG_STATE_HOME", "XDG_CONFIG_HOME"} {
		t.Setenv(key, t.TempDir())
	}
	if after, err := Local(); err != nil || after.dir == "" || after.dir != before.dir {
		t.Fatal("approval location changed with the environment", err)
	}
}

func TestUntrustedStorage(t *testing.T) {
	db := Records{dir: filepath.Join(t.TempDir(), "approval")}
	req := Request{Plan: workspace.LaunchPlan{Runtime: "kind"}}
	if err := os.Symlink(t.TempDir(), db.dir); err != nil {
		t.Fatal(err)
	}
	if err := db.Grant(req); err == nil {
		t.Fatal("wrote to a redirected approval directory")
	}
	if _, err := db.check(req); err == nil {
		t.Fatal("read a redirected approval directory")
	}
}

func TestContents(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "hook.sh")
	if err := os.WriteFile(file, []byte("first"), 0600); err != nil {
		t.Fatal(err)
	}
	first, err := contents(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(file, []byte("other"), 0600); err != nil {
		t.Fatal(err)
	}
	if next, err := contents(dir); err != nil || first == next {
		t.Fatal("hook change undetected", err)
	}
	if err = os.Symlink(file, filepath.Join(dir, "hidden")); err != nil {
		t.Fatal(err)
	}
	if _, err = contents(dir); err == nil || strings.Contains(err.Error(), "hidden") {
		t.Fatal("symlink was followed or path exposed", err)
	}
}

func TestCanonicalHome(t *testing.T) {
	actual := t.TempDir()
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(actual, alias); err != nil {
		t.Fatal(err)
	}
	throughLink, err := canonicalHome(filepath.Join(alias, "new", "state"))
	if err != nil {
		t.Fatal(err)
	}
	direct, err := canonicalHome(filepath.Join(actual, "new", "state"))
	if err != nil || throughLink != direct {
		t.Fatal("could not resolve a missing state directory under an alias", err)
	}
	if _, err := os.Stat(direct); !os.IsNotExist(err) {
		t.Fatal("review created workspace files")
	}
}

func TestRecheck(t *testing.T) {
	req := Request{
		Source: Source{Contents: "before"},
		Plan:   workspace.LaunchPlan{ID: "first", Namespace: "bothy-first"},
	}
	next := Review{Approved: true, Current: req}
	next.Current.Plan.SavedTarget = true
	if err := req.Recheck(next); err != nil {
		t.Fatal(err)
	}
	next.Current.Source.Contents = "after"
	if err := req.Recheck(next); err == nil {
		t.Fatal("adopted replacement approval during launch")
	}
	next.Current = req
	next.Current.Plan.Namespace = "bothy-second"
	if err := req.Recheck(next); err == nil {
		t.Fatal("changed workspace during launch")
	}
	next = Review{Current: req}
	if err := req.Recheck(next); err == nil {
		t.Fatal("ignored revocation")
	}
}

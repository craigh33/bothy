package workspace

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/project/config"
)

func TestWatchFiles(t *testing.T) {
	dir := t.TempDir()
	w := Workspace{File: filepath.Join(dir, "team.yml"), DataDir: dir}
	if err := os.WriteFile(w.File, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	c := w.watchFiles(config.Options{File: w.File})
	if c.files.Poll() || c.files.Poll() {
		t.Fatal("initial files triggered a reload")
	}
	for _, name := range []string{"team.yml", "team.local.yaml", ServicesFile} {
		file := filepath.Join(dir, name)
		if err := os.WriteFile(file, []byte("partial"), 0600); err != nil {
			t.Fatal(err)
		}
		if c.files.Poll() {
			t.Fatal("reloaded a partial write")
		}
		tmp := filepath.Join(dir, ".edit")
		if err := os.WriteFile(tmp, []byte("complete"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(tmp, file); err != nil {
			t.Fatal(err)
		}
		if c.files.Poll() || !c.files.Poll() || c.files.Poll() {
			t.Fatalf("expected only one reload on save of %s", name)
		}
		if err := os.Remove(file); err != nil {
			t.Fatal(err)
		}
		if c.files.Poll() || !c.files.Poll() {
			t.Fatalf("missed deletion of %s", name)
		}
	}
}

func TestPrepareReload(t *testing.T) {
	for _, tc := range []struct {
		name, edit      string
		invalid, reload bool
	}{
		{"comment", "# new comment", false, false},
		{"bad yaml", "projects: [", true, false},
		{"no services", "projects: {web: {deploy: false}}", true, false},
		{"missing build context", "projects: {web: {context: ./missing, build: true}}", true, false},
		{"add service", "projects: {api: {image: nginx}}", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, original := launchWorkspace(t)
			if _, err := w.Open("", "", false); err != nil {
				t.Fatal(err)
			}
			if err := w.SelectRuntime(cluster.Options{Runtime: "kind"}); err != nil {
				t.Fatal(err)
			}
			r := launchRunner{}
			r.install(t, w)
			w.Out = filepath.Join(w.Root, "deployments/k8s/overlays/active")
			w.ports = map[string]Binding{"web:80": {Local: 4040}}
			local := filepath.Join(w.Home, "bothy.local.yaml")
			if err := os.WriteFile(local, []byte(tc.edit), 0600); err != nil {
				t.Fatal(err)
			}
			c := w.watchFiles(config.Options{File: w.File})
			c.current = original
			err := c.prepare(w)
			if (err != nil) != tc.invalid || (c.next != nil) != tc.reload {
				t.Fatalf("prepare: %v, queued %t", err, c.next != nil)
			}
			if w.ports["web:80"].Local != 4040 || w.State.Phase != "" || len(r.deleted) > 0 {
				t.Fatal("preflight modified the active workspace")
			}
		})
	}
}

func TestReloadManagedTarget(t *testing.T) {
	w, c := launchWorkspace(t)
	if _, err := w.Open("", "", false); err != nil {
		t.Fatal(err)
	}
	if err := w.SelectRuntime(cluster.Options{Runtime: "kind"}); err != nil {
		t.Fatal(err)
	}
	r := launchRunner{}
	r.install(t, w)
	if err := w.Bind(); err != nil {
		t.Fatal(err)
	}
	if err := w.beginLaunch(c); err != nil {
		t.Fatal(err)
	}
	w.State.Phase = phaseWatching
	if err := w.launchOnce(t.Context(), "dev", c, nil); err != nil {
		t.Fatalf("reload with generated kubeconfig: %v", err)
	}
}

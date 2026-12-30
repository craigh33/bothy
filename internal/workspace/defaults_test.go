package workspace

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/host/store"
	"github.com/craigh33/bothy/internal/project/config"
	"github.com/craigh33/bothy/internal/workspace/library"
)

func importedWorkspace(t *testing.T) Workspace {
	t.Helper()
	w := Workspace{Home: t.TempDir(), File: filepath.Join(t.TempDir(), "bothy.yaml")}
	const file = `profiles: {small: [api], full: ["*"]}
projects:
  api: {image: nginx, context: .}
  web: {image: nginx}
  job: {image: nginx}
`
	if err := os.WriteFile(w.File, []byte(file), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Open("demo", "", false); err != nil {
		t.Fatal(err)
	}
	old := w.ReviewID()
	imported := library.Choices{
		Profile:  "small",
		Services: map[string]bool{"web": true},
		Sources:  map[string]string{"api": "local"},
	}
	path := filepath.Join(w.DataDir, defaultsFile)
	if err := store.Save(path, defaults{Version: 1, Current: imported}); err != nil {
		t.Fatal(err)
	}
	if err := w.Inspect("demo", ""); err != nil || w.ReviewID() == old || w.Profile() != "small" {
		t.Fatal(w.State, err)
	}
	return w
}

func TestImportedDefaults(t *testing.T) {
	w := importedWorkspace(t)
	opt := config.Options{File: w.File}
	cfg, err := w.resolve(opt)
	if err != nil || !*cfg.Projects["api"].Build || !*cfg.Projects["web"].Deploy || *cfg.Projects["job"].Deploy {
		t.Fatal(cfg, err)
	}
	plan, err := Preview(w.Home, "demo", w.Namespace, opt, cluster.Options{})
	if err != nil || plan.Profile != "small" || plan.Services[0].Source != "local" || !plan.Services[2].Default ||
		!plan.Services[2].Preset {
		t.Fatal(plan, err)
	}
	opt.Profile = "full"
	opt.Published = true
	cfg, err = w.resolve(opt)
	if err != nil || *cfg.Projects["api"].Build || !*cfg.Projects["job"].Deploy {
		t.Fatal(cfg, err)
	}
}

func TestLocalOverrides(t *testing.T) {
	w := importedWorkspace(t)
	if err := w.SetServices([]string{"web"}, "disable"); err != nil {
		t.Fatal(err)
	}
	if err := w.SaveSources([]string{"api"}, "published"); err != nil {
		t.Fatal(err)
	}
	rows, err := w.ServiceSelections(config.Options{})
	if err != nil || rows[0].Source != "published" || rows[2].Enabled || !rows[2].Default {
		t.Fatal(rows, err)
	}
	if err = w.SetServices(nil, "reset"); err != nil {
		t.Fatal(err)
	}
	if err = w.SaveSources([]string{"api"}, defaultChoice); err != nil {
		t.Fatal(err)
	}
	rows, err = w.ServiceSelections(config.Options{})
	if err != nil || rows[0].Source != "local" || !rows[2].Enabled || rows[2].Override != defaultChoice {
		t.Fatal(rows, err)
	}
}

func TestReadDefaults(t *testing.T) {
	w := Workspace{Home: t.TempDir(), File: filepath.Join(t.TempDir(), "bothy.yaml")}
	if _, err := w.Open("", "", false); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(w.DataDir, defaultsFile)
	for _, data := range []string{`{"version":2}`, `{"version":1,"extra":"bad"}`, `{"version":1,"current":{"sources":{"api":"bad"}}}`, `{"version":1}{}`} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Open("", "", false); err != nil {
			t.Fatal("settings blocked access to runtime ownership", err)
		}
		if err := w.applyDefaults(&config.Options{}); err == nil {
			t.Fatal("used unsupported settings", data)
		}
	}
}

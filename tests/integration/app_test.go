//go:build integration

package integration

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/host/store"
	"github.com/craigh33/bothy/internal/workspace"
)

func TestAppClient(t *testing.T) {
	client := app.Client{Binary: filepath.Join(t.TempDir(), "bothy"), Home: t.TempDir()}
	runKind(t, "../..", "go", "build", "-o", client.Binary, "./cmd")
	inherited := filepath.Join(t.TempDir(), "inherited")
	t.Setenv("BOTHY_HOME", inherited)
	t.Setenv("KUBECONFIG", filepath.Join(client.Home, "isolated"))
	t.Setenv("PATH", t.TempDir())

	file := filepath.Join(t.TempDir(), "bothy.yaml")
	const spec = `name: shop
profiles: {site: [api, web]}
projects:
  api: {image: nginx}
  cache: {image: valkey}
  web: {image: nginx}
`
	if err := os.WriteFile(file, []byte(spec), 0600); err != nil {
		t.Fatal(err)
	}
	w, err := app.Project(client.Home, file, "qa")
	if err != nil || w.State.String() != "shop@qa" {
		t.Fatal(w.State, err)
	}
	if err = w.SetServices([]string{"api"}, "disable"); err != nil {
		t.Fatal(err)
	}
	preview, err := app.Prepare(w, "services", map[string]string{"profile": "site"})
	if err != nil {
		t.Fatal(err)
	}
	result, err := client.Run(t.Context(), preview, app.RunOptions{})
	if err != nil {
		t.Fatal(result.Output, err)
	}
	const rows = "api bothy false disabled none cache bothy false default none web bothy true default published"
	if !strings.Contains(strings.Join(strings.Fields(result.Output), " "), rows) {
		t.Fatal(result.Output)
	}

	stale := workspace.Transition{Action: workspace.Start, File: w.File, Namespace: w.Namespace, State: w.State}
	if err = client.Transition(stale); err == nil || !strings.Contains(err.Error(), "review the action again") {
		t.Fatalf("stale selection accepted: %v", err)
	}
	w, err = app.Open(w)
	if err != nil {
		t.Fatal(err)
	}
	up, err := app.Prepare(w, app.Up, map[string]string{"runtime": "kind", "registry": "registry.invalid/demo"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.Run(t.Context(), up, app.RunOptions{})
	if err == nil || !strings.Contains(err.Error(), "confirmation required") {
		t.Fatal(err)
	}
	_, err = client.Run(t.Context(), up, app.RunOptions{Confirmed: true})
	if err == nil || !strings.Contains(err.Error(), "require an existing Kubernetes runtime") {
		t.Fatal(err)
	}
	change := workspace.Transition{
		Action: workspace.Develop, File: w.File, Namespace: w.Namespace, State: w.State,
		Launch: &workspace.LaunchOptions{
			Profile: "missing", WatchConfig: true, Target: cluster.Options{Runtime: "kind"},
		},
	}
	if err = client.Transition(change); err == nil || !strings.Contains(err.Error(), "unknown profile missing") {
		t.Fatal(err)
	}
	if _, err = os.Stat(filepath.Join(w.DataDir, "launch.lock")); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(inherited); !os.IsNotExist(err) {
		t.Fatal("client commands used the inherited home", err)
	}
}

func TestAppSnapshots(t *testing.T) {
	client := app.Client{Binary: filepath.Join(t.TempDir(), "bothy"), Home: t.TempDir()}
	runKind(t, "../..", "go", "build", "-o", client.Binary, "./cmd")
	t.Setenv("PATH", t.TempDir())
	base := t.TempDir()
	dir := filepath.Join(base, "shop")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "bothy.yaml")
	if err := os.WriteFile(file, []byte("name: shop\nprojects: {web: {image: nginx}}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	w, err := app.Project(client.Home, file, "demo")
	if err != nil {
		t.Fatal(err)
	}
	w.State.Namespace, w.State.Path = w.Namespace, w.File
	w.State.Runtime, w.State.Cluster, w.State.Phase = "kind", "bothy-demo", "stopped"
	if err = store.Save(w.StatePath, w.State); err != nil {
		t.Fatal(err)
	}
	dir = filepath.Join(w.DataDir, "postgis-snapshots", "app")
	if err = os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "example.pgc"), []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(filepath.Dir(w.File), filepath.Join(base, "moved")); err != nil {
		t.Fatal(err)
	}
	p, err := app.Prepare(w, app.Snapshots, map[string]string{app.Service: "postgis"})
	if err != nil {
		t.Fatal(err)
	}
	result, err := client.Run(t.Context(), p, app.RunOptions{})
	if err != nil || !strings.Contains(result.Output, "example") {
		t.Fatal(result.Output, err)
	}
}

func TestAppRelativeKubeconfig(t *testing.T) {
	client := app.Client{Binary: filepath.Join(t.TempDir(), "bothy"), Home: t.TempDir()}
	runKind(t, "../..", "go", "build", "-o", client.Binary, "./cmd")
	file := filepath.Join(t.TempDir(), "bothy.yaml")
	if err := os.WriteFile(file, []byte("name: shop\nprojects: {web: {image: nginx}}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	w, err := app.Project(client.Home, file, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	t.Setenv("KUBECONFIG", "ui-target.yaml")
	// kubectl reports the invalid file name without contacting a cluster.
	if err = os.WriteFile("ui-target.yaml", []byte("clusters: ["), 0600); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"doctor", app.Up} {
		values := map[string]string{"context": "team"}
		if id == app.Up {
			values["kubeconfig"] = "ui-target.yaml"
		}
		plan, err := app.Prepare(w, id, values)
		if err != nil {
			t.Fatal(err)
		}
		result, err := client.Run(t.Context(), plan, app.RunOptions{Confirmed: true})
		if err == nil || !strings.Contains(err.Error()+result.Output, "ui-target.yaml") {
			t.Errorf("%s: output %q, err %v", id, result.Output, err)
		}
	}
}

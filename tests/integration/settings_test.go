//go:build integration

package integration

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/host/store"
	"github.com/craigh33/bothy/internal/workspace"
)

const portableConfig = `name: shop
profiles: {small: [api, web]}
projects:
  api:
    image: nginx:alpine
    context: .
    env: {PRIVATE: hidden}
  web: {image: nginx:alpine}
  worker: {image: nginx:alpine}
`

func presetCheckout(t *testing.T, origin string) string {
	t.Helper()
	dir := t.TempDir()
	runKind(t, dir, "/usr/bin/git", "init", "-q")
	runKind(t, dir, "/usr/bin/git", "remote", "add", "origin", origin)
	if err := os.WriteFile(filepath.Join(dir, "bothy.yaml"), []byte(portableConfig), 0600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestPortableSettings(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "bothy")
	runKind(t, "../..", "go", "build", "-o", bin, "./cmd")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	first := presetCheckout(t, "git@example.org:team/shop.git")
	second := presetCheckout(t, "https://example.org/team/shop")
	runKind(t, second, "git", "add", "bothy.yaml")
	runKind(t, second, "git", "-c", "user.name=Test", "-c", "user.email=test@example.org", "commit", "-qm", "fixture")
	t.Setenv("HOME", t.TempDir())
	t.Setenv("PATH", t.TempDir())
	t.Setenv("BOTHY_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(t.TempDir(), "config"))
	path := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "bothy", "library.yaml")
	runKind(t, first, bin, "disable", "web", "-e", "work")
	runKind(t, first, bin, "use", "local", "api", "-e", "work")
	review := func(dir string, args ...string) workspace.SettingsReview {
		t.Helper()
		out := runKind(t, dir, append([]string{bin, "settings", "--json", "-e", "work"}, args...)...)
		var r workspace.SettingsReview
		if err := json.Unmarshal(
			[]byte(out),
			&r,
		); err != nil || r.ReviewID == "" || strings.Contains(out, "hidden") ||
			strings.Contains(out, dir) {
			t.Fatal(out, err)
		}
		return r
	}
	export := review(first, "export", "team", "--profile", "small")
	if _, err := os.Stat(os.Getenv("XDG_CONFIG_HOME")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("export preview wrote a file")
	}
	if !review(first, "export", "team", "--profile", "small", "--apply", export.ReviewID).Applied {
		t.Fatal("export failed")
	}
	data, err := os.ReadFile(path)
	if err != nil || bytes.Contains(data, []byte("hidden")) || bytes.Contains(data, []byte(first)) ||
		bytes.Contains(data, []byte("nginx")) {
		t.Fatal(string(data), err)
	}
	home := filepath.Join(t.TempDir(), "state")
	t.Setenv("BOTHY_HOME", home)
	preview := review(second, "import", "team")
	if len(preview.Changes) != 3 || preview.Applied {
		t.Fatal(preview)
	}
	if _, err = os.Stat(home); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("import preview created state")
	}
	if !review(second, "import", "team", "--apply", preview.ReviewID).Applied {
		t.Fatal("import failed")
	}
	if again := review(second, "import", "team"); len(again.Changes) != 0 {
		t.Fatal("repeat was not empty", again)
	}
	var plan workspace.LaunchPlan
	out := runKind(t, second, bin, "plan", "--json", "-e", "work")
	if err = json.Unmarshal(
		[]byte(out),
		&plan,
	); err != nil || plan.Profile != "small" || len(plan.Services) != 3 || plan.Services[0].Source != "local" || plan.Services[1].Enabled || plan.Services[2].Enabled ||
		plan.SavedTarget {
		t.Fatal(out, err)
	}
	if _, err = os.Stat(filepath.Join(home, "stacks", plan.ID, "state.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("copied runtime state")
	}
	if result := runKind(t, second, bin, "list", "--offline", "--json"); strings.Contains(result, "shop") {
		t.Fatal("import created a runtime", result)
	}
	status := runKind(t, second, bin, "trust", "status", "--runtime", "kind", "-e", "work", "--json")
	var trust struct {
		Approved bool `json:"approved"`
	}
	if err = json.Unmarshal([]byte(status), &trust); err != nil || trust.Approved {
		t.Fatal("a new checkout needs fresh approval", err)
	}
	undo := review(second, "undo")
	if !review(second, "undo", "--apply", undo.ReviewID).Applied {
		t.Fatal("undo failed")
	}
	if again := review(second, "import", "team"); len(again.Changes) != 3 {
		t.Fatal("rollback lost settings", again)
	}
}

func TestSettingsConfirmation(t *testing.T) {
	dir := presetCheckout(t, "https://example.org/team/shop")
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	home := t.TempDir()
	w, err := app.Project(home, filepath.Join(dir, "bothy.yaml"), "demo")
	if err != nil {
		t.Fatal(err)
	}
	client := app.Client{Home: home}
	values := map[string]string{"name": "team", "profile": "small"}
	export, err := app.Prepare(w, "settings export", values)
	if err != nil || !strings.Contains(export.SettingsDiff(fmt.Sprintf), "small") {
		t.Fatal(export, err)
	}
	if _, err = client.Run(t.Context(), export, app.RunOptions{}); err == nil {
		t.Fatal("saved without confirmation")
	}
	confirmed := app.RunOptions{Confirmed: true}
	if _, err = client.Run(t.Context(), export, confirmed); err != nil {
		t.Fatal(err)
	}
	input := map[string]string{"name": "team"}
	stale, err := app.Prepare(w, "settings import", input)
	if err != nil {
		t.Fatal(err)
	}
	if err = w.SetServices([]string{"web"}, "disable"); err != nil {
		t.Fatal(err)
	}
	if _, err = client.Run(t.Context(), stale, confirmed); err == nil {
		t.Fatal("missed concurrent service switch")
	}
	stale, err = app.Prepare(w, "settings import", input)
	if err != nil {
		t.Fatal(err)
	}
	if err = w.SaveSources([]string{"api"}, "local"); err != nil {
		t.Fatal(err)
	}
	if _, err = client.Run(t.Context(), stale, confirmed); err == nil {
		t.Fatal("missed concurrent source edit")
	}
	ready, err := app.Prepare(w, "settings import", input)
	if err != nil || !strings.Contains(ready.SettingsDiff(fmt.Sprintf), "Keep local services.web") {
		t.Fatal(ready, err)
	}
	result, err := client.Run(t.Context(), ready, confirmed)
	if err != nil || result.Opened == nil || result.Opened.Profile() != "small" {
		t.Fatal(result, err)
	}
}

func TestSettingsRejectsMismatches(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "bothy")
	runKind(t, "../..", "go", "build", "-o", bin, "./cmd")
	t.Setenv("BOTHY_HOME", filepath.Join(t.TempDir(), "absent"))
	dir := presetCheckout(t, "https://example.org/team/shop")
	path := filepath.Join(t.TempDir(), "library.yaml")
	const template = `version: 1
workspaces:
  demo:
    repository: https://example.org/team/shop
    environment: default
    config: bothy.yaml
    profile: small
    services: {web: false}
`
	for _, tc := range []struct{ old, next string }{
		{"team/shop", "team/other"}, {"bothy.yaml", "nested/bothy.yaml"}, {"default", "work"},
		{"small", "missing"}, {"web", "unknown"}, {"web: false", "web: false, api: false"},
		{"small", "small\n    token: hidden"},
	} {
		data := []byte(strings.Replace(template, tc.old, tc.next, 1))
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(bin, "settings", "import", "demo", "--library", path, "--json")
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err == nil || bytes.Contains(out, []byte("hidden")) {
			t.Fatal(tc, string(out), err)
		}
	}
	runKind(t, dir, "/usr/bin/git", "remote", "set-url", "origin", "https://hidden@example.org/team/shop.git")
	cmd := exec.Command(bin, "settings", "export", "demo", "--json")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err == nil || bytes.Contains(out, []byte("hidden")) {
		t.Fatal(string(out), err)
	}
	if _, err := os.Stat(os.Getenv("BOTHY_HOME")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("rejected input created files")
	}
}

func TestSettingsWriterLocks(t *testing.T) {
	dir := presetCheckout(t, "https://example.org/team/shop")
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	home := t.TempDir()
	w, err := app.Project(home, filepath.Join(dir, "bothy.yaml"), "demo")
	if err != nil {
		t.Fatal(err)
	}
	client := app.Client{Home: home}
	confirmed := app.RunOptions{Confirmed: true}
	ready, err := app.Prepare(w, "settings export", map[string]string{"name": "team"})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"services.lock", "launch.lock"} {
		lock, lockErr := store.Lock(filepath.Join(w.DataDir, name), true)
		if lockErr != nil {
			t.Fatal(lockErr)
		}
		_, runErr := client.Run(t.Context(), ready, confirmed)
		if lock.Close() != nil || runErr == nil {
			t.Fatal("did not respect", name)
		}
	}

	if _, err = os.Stat(
		filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "bothy", "library.yaml"),
	); !errors.Is(
		err,
		os.ErrNotExist,
	) {
		t.Fatal("created a library during a concurrent write")
	}
}

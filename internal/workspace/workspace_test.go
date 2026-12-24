package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSelect(t *testing.T) {
	states := []State{
		{Name: "shop", Namespace: "bothy-aaaaaaaaaaaa", Path: "a"},
		{Name: "shop", Namespace: "bothy-bbbbbbbbbbbb", Path: "b"},
		{Name: "tools", Namespace: "bothy-cccccccccccc", Path: "c"},
		{Name: "shop", Environment: "review", Namespace: "bothy-dddddddddddd", Path: "d"},
		{Name: "unused"},
	}
	for selector, want := range map[string]string{"aaaaaaaaaaaa": "a", "bbbbbbbbbbbb": "b", "tools": "c", "tools@default": "c", "shop@review": "d", "dddddddddddd": "d"} {
		got, err := Select(states, selector)
		if err != nil || got.Path != want {
			t.Fatalf("%s: got %q, %v", selector, got.Path, err)
		}
	}
	for selector, want := range map[string]string{"shop": "ambiguous", "unused": "unknown", "missing": "unknown"} {
		if _, err := Select(states, selector); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("%s: %v", selector, err)
		}
	}
}

func TestOpen(t *testing.T) {
	home := t.TempDir()
	w := Workspace{Home: home, File: filepath.Join(home, "bothy.yaml")}
	lock, err := w.Open("preview", "", true)
	if err != nil {
		t.Fatal(err)
	}
	other := Workspace{Home: home, File: w.File}
	if _, err := other.Open(
		"preview",
		w.Namespace,
		true,
	); err == nil ||
		!strings.Contains(err.Error(), "stop the current launch") {
		t.Fatalf("second launch acquired the lock: %v", err)
	}
	if _, err := other.Open("", w.Namespace, false); err == nil || !strings.Contains(err.Error(), "identity changed") {
		t.Fatalf("accepted another environment: %v", err)
	}
	if err := lock.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(w.StatePath, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := other.Open("preview", w.Namespace, true); err == nil {
		t.Fatal("accepted invalid state")
	}
	if err := os.WriteFile(w.StatePath, []byte(`{"name":"shop","phase":"stopped"}`), 0600); err != nil {
		t.Fatal(err)
	}
	lock, err = other.Open("preview", w.Namespace, true)
	if err != nil {
		t.Fatalf("failed read left the workspace locked: %v", err)
	}
	if err := lock.Close(); err != nil {
		t.Fatal(err)
	}
	if other.State.String() != "shop@preview" || other.State.Phase != "stopped" {
		t.Fatalf("state = %+v", other.State)
	}
}

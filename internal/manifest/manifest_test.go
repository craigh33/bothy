package manifest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolve(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "kustomization.yaml")
	if err := Write(path, object{
		"resources":          []string{"app.yaml"},
		"images":             []object{{"name": "web", "newTag": "latest"}},
		"configMapGenerator": []object{{"name": "api", "literals": []string{"version=1"}}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := Resolve(dir, "sha256:abc", "2"); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got := string(b)
	for _, want := range []string{"digest: sha256:abc", "version=2", "app.yaml", "name: web"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in %s", want, got)
		}
	}
	if strings.Contains(got, "newTag") || strings.Contains(got, "version=1") {
		t.Fatalf("stale overlay %s", got)
	}
}

func TestResolveInvalid(t *testing.T) {
	for _, input := range []string{"{", "images: []", "images: [web]", "images: [{name: api}, {name: web}]", "images: [{name: web}]"} {
		t.Run(input, func(t *testing.T) {
			dir := t.TempDir()
			file := filepath.Join(dir, "kustomization.yaml")
			if err := os.WriteFile(file, []byte(input), 0600); err != nil {
				t.Fatal(err)
			}
			if err := Resolve(dir, "sha256:digest", "42"); err == nil {
				t.Fatal("accepted incomplete overlay")
			}
			if got, err := os.ReadFile(file); err != nil || string(got) != input {
				t.Fatalf("changed source: %s, %v", got, err)
			}
		})
	}
}

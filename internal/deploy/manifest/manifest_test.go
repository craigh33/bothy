package manifest

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/craigh33/bothy/deployments"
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

func TestClaim(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, deployments.LocalOverlay, "db", "resources/pvc.yaml")
	spec := object{"storageClassName": "standard", "resources": object{"requests": object{"storage": "1Gi"}}}
	want := object{"metadata": object{"name": "db-data"}, "spec": spec}
	if err := Write(path, want); err != nil {
		t.Fatal(err)
	}
	existing, err := Claim(root, "db", true)
	if err != nil {
		t.Fatal(err)
	}
	managed, err := Claim(root, "db", false)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(managed, want) {
		t.Fatalf("managed storage claim changed: %v", managed)
	}
	delete(spec, "storageClassName")
	if !reflect.DeepEqual(existing, want) {
		t.Fatalf("expected only storageClassName omitted: %v", existing)
	}
}

func TestClaimInvalid(t *testing.T) {
	root := t.TempDir()
	if _, err := Claim(root, "db", true); err == nil {
		t.Fatal("accepted missing claim")
	}
	path := filepath.Join(root, deployments.LocalOverlay, "db", "resources/pvc.yaml")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	for _, input := range []string{"{", "kind: PersistentVolumeClaim", "spec: invalid"} {
		if err := os.WriteFile(path, []byte(input), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Claim(root, "db", true); err == nil {
			t.Errorf("accepted invalid claim %q", input)
		}
	}
}

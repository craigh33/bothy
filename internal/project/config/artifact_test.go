package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveImage(t *testing.T) {
	dir := t.TempDir()
	const spec = `projects:
  api: {artifact: {file: missing.json, image: api}, context: ./api}
  worker: {artifact: {file: builds.json, image: worker}}
  skipped: {artifact: {file: missing.json, image: absent}, deploy: false}
  pinned: {image: "registry.example:5000/thing@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}
`
	file := filepath.Join(dir, "bothy.yaml")
	if err := os.WriteFile(file, []byte(spec), 0600); err != nil {
		t.Fatal(err)
	}
	digest := "@sha256:" + strings.Repeat("a", 64)
	result := `{"builds":[{"imageName":"other","tag":"ignored"},{"imageName":"worker","tag":"host:443/build:v1` +
		digest + `"}]}`
	if err := os.WriteFile(filepath.Join(dir, "builds.json"), []byte(result), 0600); err != nil {
		t.Fatal(err)
	}
	for _, opts := range []Options{
		{File: file, Services: []string{"api"}},
		{File: file, Sources: map[string]string{"api": "local"}},
	} {
		c, err := Read(file, false)
		if err != nil {
			t.Fatal(err)
		}
		if err = c.Resolve(opts); err != nil {
			t.Fatal(err)
		}
		if !*c.Projects["api"].Build || *c.Projects["worker"].Build || *c.Projects["skipped"].Deploy {
			t.Fatal("unexpected build selection")
		}
		if got := c.Projects["worker"].Image; got != "host:443/build"+digest {
			t.Fatalf("worker = %q", got)
		}
		if got := c.Projects["pinned"].Image; got != "registry.example:5000/thing"+digest {
			t.Fatalf("pinned = %q", got)
		}
	}
}

func TestResolveImageInvalid(t *testing.T) {
	dir := t.TempDir()
	external := filepath.Join(t.TempDir(), "builds.json")
	if err := os.WriteFile(external, []byte(`{"builds":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(external, filepath.Join(dir, "outside")); err != nil {
		t.Fatal(err)
	}
	const entry = `{"imageName":"worker","tag":"example:latest"}`
	a := &ImageArtifact{File: "builds.json", Image: "worker"}
	for _, tc := range []struct {
		name string
		p    Project
		data string
		want string
	}{
		{"no match", Project{Artifact: a}, `{"builds":[]}`, "no build"},
		{"duplicate", Project{Artifact: a}, `{"builds":[` + entry + "," + entry + `]}`, "multiple builds"},
		{"mutable", Project{Artifact: a}, `{"builds":[` + entry + `]}`, "digest"},
		{"malformed", Project{Artifact: a}, `{"builds":[]}` + "SECRET", "JSON"},
		{"missing", Project{Artifact: &ImageArtifact{File: "absent", Image: "api"}}, "", "regular file"},
		{"escape", Project{Artifact: &ImageArtifact{File: "../SECRET", Image: "api"}}, "", "relative"},
		{"URL", Project{Artifact: &ImageArtifact{File: "https://host/SECRET", Image: "api"}}, "", "relative"},
		{"symlink", Project{Artifact: &ImageArtifact{File: "outside", Image: "api"}}, "", "regular file"},
		{"empty", Project{Artifact: &ImageArtifact{}}, "", "artifact.image"},
		{"conflict", Project{Image: "example", Artifact: a}, "", "cannot be combined"},
		{"override", Project{Tag: "latest", Artifact: a}, "", "cannot be combined"},
		{"short", Project{Image: "example@sha256:abc"}, "", "digest"},
		{"tag", Project{Image: "example@sha256:abc", Tag: "latest"}, "", "tag or digest"},
		{"credentials", Project{Image: "user:SECRET@host/api@sha256:" + strings.Repeat("a", 64)}, "", "digest"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(filepath.Join(dir, a.File), []byte(tc.data), 0600); err != nil {
				t.Fatal(err)
			}
			cfg := Config{Projects: map[string]*Project{"worker": &tc.p}}
			err := cfg.Resolve(Options{File: filepath.Join(dir, "bothy.yaml"), Published: true})
			if !errors.Is(err, ErrImage) || !strings.Contains(err.Error(), tc.want) ||
				strings.Contains(err.Error(), "SECRET") {
				t.Fatal(err)
			}
		})
	}
}

func TestReviewedArtifact(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Mkdir(filepath.Join(root, ".git"), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(".git", filepath.Join(root, "alias")); err != nil {
		t.Fatal(err)
	}
	data := `{"builds":[{"imageName":"worker","tag":"worker@sha256:` + strings.Repeat("a", 64) + `"}]}`
	if err = os.WriteFile(filepath.Join(root, "builds.json"), []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{".git/missing", "../missing", "alias/config", "builds.json"} {
		t.Run(file, func(t *testing.T) {
			cfg := Config{Projects: map[string]*Project{
				"worker": {Artifact: &ImageArtifact{File: file, Image: "worker"}},
			}}
			err := cfg.Resolve(Options{File: filepath.Join(root, "bothy.yaml"), ReviewRoot: root})
			if file == "builds.json" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || !strings.Contains(err.Error(), "reviewed") || errors.Is(err, ErrImage) {
				t.Fatalf("expected rejection before reading the build result, got %v", err)
			}
		})
	}
}

func TestBuildResults(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "builds.json")
	want := "example/api@sha256:" + strings.Repeat("a", 64)
	data := `{"builds":[{"imageName":"api","tag":"` + want + `"}]}`
	if err := os.WriteFile(file, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	results := buildResults{}
	for _, name := range []string{"builds.json", "./builds.json"} {
		got, err := results.lookup(dir, "", ImageArtifact{File: name, Image: "api"})
		if err != nil || got != want {
			t.Fatalf("got %q, want %q, err = %v", got, want, err)
		}
		if err := os.WriteFile(file, []byte("{}"), 0600); err != nil {
			t.Fatal(err)
		}
	}
}

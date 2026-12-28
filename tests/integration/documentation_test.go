//go:build integration

package integration

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/config"
)

func TestProjectDocumentation(t *testing.T) {
	data, err := os.ReadFile("../../docs/projects.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, schema := range []reflect.Type{
		reflect.TypeFor[config.Project](),
		reflect.TypeFor[config.Helm](),
		reflect.TypeFor[config.Config](),
	} {
		for i := range schema.NumField() {
			field := schema.Field(i)
			key, _, _ := strings.Cut(field.Tag.Get("yaml"), ",")
			if key == "-" {
				continue
			}
			if key == "" {
				key = strings.ToLower(field.Name)
			}
			if !strings.Contains(string(data), "\n| `"+key+"` |") {
				t.Errorf("document %s.%s in docs/projects.md", schema.Name(), key)
			}
		}
	}
}

func TestDocumentedExamples(t *testing.T) {
	for _, tc := range []struct {
		example string
		guide   string
	}{
		{"welcome", "getting-started.md"},
		{"cloud", "cloud-services.md"},
		{"helm-remote", "manifests.md"},
	} {
		t.Run(tc.example, func(t *testing.T) {
			file, err := filepath.Abs(filepath.Join("../../examples", tc.example, "bothy.yaml"))
			if err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			guide, err := os.ReadFile(filepath.Join("../../docs", tc.guide))
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Contains(guide, []byte("```yaml\n"+string(data)+"```")) {
				t.Errorf("update the %s example in docs/%s to match %s", tc.example, tc.guide, file)
			}
			cfg, err := config.Read(file, false)
			if err != nil {
				t.Fatal(err)
			}
			if err := cfg.Resolve(config.Options{File: file}); err != nil {
				t.Fatal(err)
			}
		})
	}
}

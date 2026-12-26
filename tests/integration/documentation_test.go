//go:build integration

package integration

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/craigh33/bothy/internal/config"
)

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

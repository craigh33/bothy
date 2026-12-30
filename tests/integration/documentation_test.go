//go:build integration

package integration

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/project/config"
)

func TestDocumentedCommands(t *testing.T) {
	dir := t.TempDir()
	bin := os.Getenv("BOTHY_TEST_CLI")
	if bin == "" {
		bin = filepath.Join(dir, "bothy")
		runKind(t, "../..", "go", "build", "-o", bin, "./cmd")
	}
	var guides []string
	err := filepath.WalkDir("../../docs", func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() && filepath.Ext(path) == ".md" {
			guides = append(guides, path)
		}
		return nil
	})
	if err != nil || len(guides) == 0 {
		t.Fatalf("finding guides: %v", err)
	}

	// Compare inline and standalone examples with help. Never execute the examples.
	command := regexp.MustCompile("(?m)(?:^ *|`)bothy ([a-z][a-z0-9-]*)[^`\n]*")
	help := make(map[string]string)
	for _, file := range append(guides, "../../README.md", "../../.agents/skills/bothy/SKILL.md") {
		t.Run(strings.TrimPrefix(file, "../../"), func(t *testing.T) {
			data, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			for _, example := range command.FindAllStringSubmatch(string(data), -1) {
				name := example[1]
				if help[name] == "" {
					help[name] = runKind(t, dir, bin, name, "--help")
				}
				checkDocumentedFlags(t, strings.TrimLeft(example[0], " `"), help[name])
			}
		})
	}
}

func checkDocumentedFlags(t *testing.T, example, help string) {
	t.Helper()
	// Only match definitions. Descriptions sometimes mention flags from other commands.
	definition := regexp.MustCompile(`(?m)^ *(?:(-[a-z]), )?(--[a-z][a-z0-9-]*)\b`)
	flags := map[string]bool{"--help": true}
	for _, flag := range definition.FindAllStringSubmatch(help, -1) {
		if flag[1] != "" {
			flags[flag[1]] = true
		}
		flags[flag[2]] = true
	}
	option := regexp.MustCompile(`\s(--?[a-z][a-z0-9-]*)`)
	for _, flag := range option.FindAllStringSubmatch(example, -1) {
		if !flags[flag[1]] {
			t.Errorf("unknown flag %s in %q", flag[1], example)
		}
	}
}

func TestProjectDocumentation(t *testing.T) {
	data, err := os.ReadFile("../../docs/reference/projects.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, schema := range []reflect.Type{
		reflect.TypeFor[config.Project](),
		reflect.TypeFor[config.Helm](),
		reflect.TypeFor[config.Config](),
		reflect.TypeFor[config.ExternalWorkload](),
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
				t.Errorf("document %s.%s in docs/reference/projects.md", schema.Name(), key)
			}
		}
	}
}

func TestDocumentedExamples(t *testing.T) {
	for _, tc := range []struct {
		example string
		guide   string
	}{
		{"welcome", "tutorials/getting-started.md"},
		{"cloud", "guides/cloud-services.md"},
		{"ownership", "reference/projects.md"},
		{"linked", "reference/projects.md"},
		{"existing-secret", "reference/projects.md"},
		{"overlay", "guides/manifests.md"},
		{"helm-remote", "guides/manifests.md"},
		{"artifacts", "reference/projects.md"},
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

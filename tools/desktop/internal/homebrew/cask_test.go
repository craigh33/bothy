package homebrew

import (
	"strings"
	"testing"
)

func TestCaskDefinition(t *testing.T) {
	a, b := strings.Repeat("a", 64), strings.Repeat("b", 64)
	for _, tc := range []struct {
		name    string
		sums    map[string]string
		target  string
		entries []string
	}{
		{"arm", map[string]string{arm: a}, arm, []string{"depends_on arch: :arm64", a}},
		{"intel", map[string]string{intel: b}, intel, []string{"depends_on arch: :x86_64", b}},
		{"both", map[string]string{arm: a, intel: b}, "#{arch}", []string{`arch arm: "arm64", intel: "amd64"`, a, b}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := caskDefinition("1.2.3", tc.sums)
			const prefix = "github.com/craigh33/bothy/releases/download/v#{version}/bothy-desktop_darwin_"
			for _, want := range append(tc.entries, `version "1.2.3"`, `app "Bothy.app"`, "depends_on :macos",
				"depends_on formula: %w[docker docker-buildx docker-compose helm@3 kind kubernetes-cli kustomize skaffold]", prefix+tc.target+".zip") {
				if !strings.Contains(got, want) {
					t.Errorf("missing %q in generated cask\n%s", want, got)
				}
			}
			if strings.Contains(got, "binary ") || strings.Contains(got, ":no_check") {
				t.Fatal("cask links a global CLI or disables integrity checks")
			}
		})
	}
}

func TestWriteCask(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := WriteCask(t.Context(), "1.2.3"); err == nil || !strings.Contains(err.Error(), "signed, notarized") {
		t.Fatal("expected missing archives to block cask generation", err)
	}
}

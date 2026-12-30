package skaffold

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestPreview(t *testing.T) {
	file, err := filepath.Abs("../../../examples/team-skaffold/bothy.yaml")
	if err != nil {
		t.Fatal(err)
	}
	p, err := Preview(file, "catalog")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(p.Dependencies, []string{"network"}) || !slices.Equal(p.Modules, []string{"web"}) ||
		p.Profile != "local" ||
		!slices.Equal(p.Hooks, []string{"web before deploy on host"}) ||
		len(p.Resources) != 2 ||
		len(p.Forwards) != 1 {
		t.Fatalf("invalid plan: %+v", p)
	}
	data, err := json.Marshal(p)
	if err != nil || strings.Contains(string(data), "Deploying") || strings.Contains(string(data), filepath.Dir(file)) {
		t.Fatal("preview exposed host inputs", err)
	}
}

func TestUnsupportedInput(t *testing.T) {
	for _, tc := range []struct{ name, file, from, to string }{
		{"context override", "skaffold.yaml", "  kubectl: {}", "  kubeContext: foreign\n  kubectl: {}"},
		{"remote dependency", "skaffold.yaml", "configs: [network]", "git: {repo: https://invalid}"},
		{"unknown dependency", "skaffold.yaml", "configs: [network]", "configs: [missing]"},
		{"cycle", "skaffold.yaml", "configs: [network]", "configs: [web]"},
		{"unsupported profile", "skaffold.yaml", "portForward:", "patches: []\n    portForward:"},
		{"missing module", "bothy.yaml", "modules: [web]", "modules: [other]"},
		{"missing profile", "bothy.yaml", "profile: local", "profile: absent"},
		{"reserved", "bothy.yaml", "namespace: team-catalog", "namespace: bothy-private"},
		{"escape", "skaffold.yaml", "network.yaml", "../outside.yaml"},
		{"public", "skaffold.yaml", "127.0.0.1", "0.0.0.0"},
		{"namespace", "network.yaml", "{name: catalog}", "{name: catalog, namespace: default}"},
		{"global", "network.yaml", "kind: Service", "kind: Namespace"},
		{"empty", "network.yaml", "apiVersion: v1", "apiVersion: v1bad"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			if err = os.CopyFS(dir, os.DirFS("../../../examples/team-skaffold")); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, tc.file)
			b, err := os.ReadFile(path)
			if err != nil || !strings.Contains(string(b), tc.from) {
				t.Fatal("fixture changed", err)
			}
			if err = os.WriteFile(path, []byte(strings.Replace(string(b), tc.from, tc.to, 1)), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err = Preview(filepath.Join(dir, "bothy.yaml"), "catalog"); err == nil {
				t.Fatal("accepted unsupported input")
			}
		})
	}
}

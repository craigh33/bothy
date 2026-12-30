package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestExternalWorkloads(t *testing.T) {
	const project = "projects: {api: {image: nginx}}\n"
	const linked = "{owner: linked, context: team-dev, namespace: payments, deployment: cards}"
	file := filepath.Join(t.TempDir(), "bothy.yaml")
	for _, tc := range []struct{ name, spec string }{
		{"managed", "external: {api: " + linked + "}"},
		{"job", "jobs: {task: {image: nginx}}\nexternal: {task: " + linked + "}"},
		{"addon", "addons: [postgres]\nexternal: {postgres: " + linked + "}"},
		{"invalid owner", "external: {pay: {owner: bothy, context: dev, namespace: demo, deployment: pay}}"},
		{"missing context", "external: {pay: {owner: linked, namespace: demo, deployment: pay}}"},
		{"duplicate target", "external: {a: " + linked +
			", b: {owner: skaffold, context: team-dev, namespace: payments, deployment: cards, container: sidecar}}"},
		{"url", "external: {pay: {owner: linked, context: 'https://host/', namespace: demo, deployment: pay}}"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(file, []byte(project+tc.spec), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := Read(file, false); err == nil {
				t.Fatal("accepted invalid ownership")
			}
		})
	}
}

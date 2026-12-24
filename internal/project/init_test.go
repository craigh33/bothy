package project

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCompose(t *testing.T) {
	for _, tc := range []struct {
		name, spec string
		ok         bool
	}{
		{"ports", `image: nginx, ports: ["127.0.0.1:8080:80", 9000], environment: {MODE: "yes"}`, true},
		{"commands", `image: busybox, command: ["sleep","30"], entrypoint: ["env"]`, true},
		{"build", `build: {context: ../src, dockerfile: Containerfile}`, true},
		{"volumes", "image: busybox, volumes: [data]", false},
		{"remote", "build: https://example.com/repo", false},
		{"depends", "image: nginx, depends_on: [db]", false},
		{"interpolation", "image: $REGISTRY/app", false},
		{"env", "image: nginx, environment: {DEBUG: true}", false},
		{"udp", `image: dns, ports: ["53/udp"]`, false},
		{"invalidPort", `image: dns, ports: ["0:80"]`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "compose.yaml")
			if err := os.WriteFile(path, []byte("services:\n  web: {"+tc.spec+"}\n"), 0600); err != nil {
				t.Fatal(err)
			}
			services, err := compose(path)
			if tc.ok != (err == nil) {
				t.Fatalf("unexpected result: %v, %v", services, err)
			}
			p := services["web"]
			switch tc.name {
			case "ports":
				if len(p.Ports) != 2 || p.Ports[0].Local != 8080 || p.Env["MODE"] != "yes" {
					t.Fatal(p)
				}
			case "commands":
				if p.Container["args"][1] != "30" || p.Container["command"][0] != "env" {
					t.Fatal(p)
				}
			case "build":
				if !p.Build || p.Dockerfile != "Containerfile" || !strings.HasSuffix(p.Context, "src") {
					t.Fatal(p)
				}
			}
		})
	}
}

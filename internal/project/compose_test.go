package project

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/craigh33/bothy/internal/project/config"
)

func TestCompose(t *testing.T) {
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	src, err := filepath.Rel(cwd, filepath.Join(filepath.Dir(root), "src"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, spec string
		want       *service
	}{
		{
			"ports", `image: nginx, ports: ["127.0.0.1:8080:80", 9000], environment: {MODE: "yes"}`,
			&service{
				Image: "nginx", Ports: []config.Port{{Port: 80, Local: 8080}, {Port: 9000, Local: 9000}},
				Env: map[string]string{"MODE": "yes"}, Container: map[string][]string{},
			},
		},
		{
			"commands", `image: busybox, command: ["sleep","30"], entrypoint: ["env"]`,
			&service{
				Image: "busybox", Env: map[string]string{},
				Container: map[string][]string{"args": {"sleep", "30"}, "command": {"env"}},
			},
		},
		{
			"build", `build: {context: ../src, dockerfile: Containerfile}`,
			&service{
				Build: true, Dockerfile: "Containerfile", Context: src,
				Env: map[string]string{}, Container: map[string][]string{},
			},
		},
		{"missingImage", "ports: [80]", nil},
		{"buildArgs", "build: {context: ., args: {MODE: test}}", nil},
		{"volumes", "image: busybox, volumes: [data]", nil},
		{"remote", "build: https://example.com/repo", nil},
		{"depends", "image: nginx, depends_on: [db]", nil},
		{"interpolation", "image: $REGISTRY/app", nil},
		{"env", "image: nginx, environment: {DEBUG: true}", nil},
		{"udp", `image: dns, ports: ["53/udp"]`, nil},
		{"invalidPort", `image: dns, ports: ["0:80"]`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(root, tc.name+".yaml")
			if err := os.WriteFile(path, []byte("services:\n  web: {"+tc.spec+"}\n"), 0600); err != nil {
				t.Fatal(err)
			}
			services, err := compose(cwd, path)
			if tc.want == nil {
				if err == nil {
					t.Fatalf("unexpected services: %v", services)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			p := services["web"]
			if !reflect.DeepEqual(p, *tc.want) {
				t.Fatalf("got %+v, want %+v", p, *tc.want)
			}
		})
	}
}

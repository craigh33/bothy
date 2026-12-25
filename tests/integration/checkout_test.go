//go:build integration

package integration

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/craigh33/bothy/deployments"
)

type devConfigCase struct {
	name, override, want string
	legacy, current      bool
}

func TestDevConfig(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "checkout")
	build := exec.Command("go", "build", "-o", bin, "./tools/checkout")
	build.Dir = "../.."
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v: %s", err, out)
	}
	template, err := os.ReadFile("../../configs/dev.yaml.example")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []devConfigCase{
		{"first run", "", "web", false, false},
		{"existing checkout", "", "legacy", true, false},
		{"prefer new location", "", "saved", true, true},
		{"explicit override", "other.yaml", "custom", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, want := tc.prepare(t, template)
			cmd := exec.Command(bin, "dev-config")
			cmd.Dir = root
			cmd.Env = []string{"DEV_CONFIG=" + tc.override}
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%v: %s", err, out)
			}
			data, err := os.ReadFile(filepath.Join(root, "deployments/k8s/overlays/.local-dev/kustomization.yaml"))
			if err != nil || !bytes.Contains(data, []byte("apps/"+tc.want)) {
				t.Fatalf("workloads %s: %v", data, err)
			}
			data, err = os.ReadFile(filepath.Join(root, "configs/dev.yaml"))
			if want == nil {
				if !os.IsNotExist(err) {
					t.Fatalf("unexpected new config: %v", err)
				}
			} else if err != nil || !bytes.Equal(data, want) {
				t.Fatalf("config %q: %v", data, err)
			}
		})
	}
}

func (tc devConfigCase) prepare(t *testing.T, template []byte) (string, []byte) {
	t.Helper()
	root, err := deployments.Install(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "configs"), 0700); err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{
		"configs/dev.yaml.example": template,
		"other.yaml":               []byte("projects: {custom: {deploy: true, image: nginx}}"),
	}
	if tc.legacy {
		files["dev.yaml"] = []byte("projects: {legacy: {deploy: true, image: nginx}}")
	}
	if tc.current {
		files["configs/dev.yaml"] = []byte("projects: {saved: {deploy: true, image: nginx}}")
	}
	for file, data := range files {
		if err := os.WriteFile(filepath.Join(root, file), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	want := files["configs/dev.yaml"]
	if !tc.current && !tc.legacy {
		want = template
	}
	return root, want
}

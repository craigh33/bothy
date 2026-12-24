package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestLaunch(t *testing.T) {
	if os.Getenv("BOTHY_TEST_LAUNCH") == "1" {
		os.Args = []string{"bothy", "--help"}
		main()
		return
	}
	dir := t.TempDir()
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		cmd := exec.Command(binary, "-test.run=^TestLaunch$")
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "BOTHY_HOME="+filepath.Join(dir, "state with spaces"), "BOTHY_TEST_LAUNCH=1")
		out, err := cmd.CombinedOutput()
		if err != nil || !strings.Contains(string(out), "bothy dev") {
			t.Fatalf("launch %d: %v: %s", i, err, out)
		}
	}
	copies, err := filepath.Glob(filepath.Join(dir, "state with spaces", "engine-*"))
	if err != nil || len(copies) != 1 {
		t.Fatalf("installed engines: %v %v", copies, err)
	}
	for _, name := range []string{"scripts/configure_dev.py", "scripts/setup_cluster.sh", "deployments/k8s/overlays/local/postgres/kustomization.yaml", ".bothy"} {
		if _, err := os.Stat(filepath.Join(copies[0], name)); err != nil {
			t.Error(err)
		}
	}
}

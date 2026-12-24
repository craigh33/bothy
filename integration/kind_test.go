//go:build integration

package integration

import (
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestKind(t *testing.T) {
	if os.Getenv("CLUSTER_NAME") != "bothy-local" || os.Getenv("RUNNER_TEMP") == "" {
		t.Skip("requires a disposable Kind runner")
	}
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(os.Getenv("RUNNER_TEMP"), "bothy")
	run := func(dir string, args ...string) string {
		t.Helper()
		cmd := exec.Command(args[0], args[1:]...)
		cmd.Dir = dir
		t.Log(args)
		data, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s", err, data)
		}
		return string(data)
	}
	client := http.Client{Timeout: 3 * time.Second}
	check := func(address string) {
		t.Helper()
		for range 15 {
			r, err := client.Get("http://" + address + "/")
			if err == nil {
				body, err := io.ReadAll(r.Body)
				r.Body.Close()
				if err == nil && strings.Contains(string(body), "Welcome to nginx") {
					return
				}
			}
			time.Sleep(time.Second)
		}
		t.Fatalf("no Nginx response at %s", address)
	}
	dirs := []string{t.TempDir(), t.TempDir()}
	var addresses []string
	for _, dir := range dirs {
		run(dir, binary, "init")
		run(dir, binary, "up", "--runtime", "kind")
		fields := strings.Fields(run(dir, binary, "ports"))
		if len(fields) != 2 || fields[0] != "web:80" {
			t.Fatal(fields)
		}
		addresses = append(addresses, fields[1])
		check(fields[1])
	}
	if addresses[0] == addresses[1] {
		t.Fatal("workspace ports collided")
	}
	run(dirs[0], binary, "down")
	check(addresses[1])
	run(dirs[1], binary, "down")
	t.Setenv("KUBECONFIG", filepath.Join(root, ".bothy/kind-bothy-local.kubeconfig"))
	run(root, "make", "setup", "DEV_CONFIG=examples/smoke.yaml")
	run(root, "make", "run", "DEV_CONFIG=examples/smoke.yaml")
	run(root, "kubectl", "-n", "bothy", "wait", "--for=condition=complete", "job/prepare", "--timeout=60s")
	page := run(root, "kubectl", "-n", "bothy", "exec", "deployment/web", "--", "wget", "-qO-", "http://site:80")
	if !strings.Contains(page, "Hello from Bothy") {
		t.Fatal(page)
	}
	run(root, "make", "run", "DEV_CONFIG=examples/cgo.yaml")
	vips := run(root, "kubectl", "-n", "bothy", "exec", "deployment/site", "--", "wget", "-qO-", "http://vips:8080")
	if !regexp.MustCompile(`^libvips [0-9]+\.[0-9]+\.[0-9]+$`).MatchString(strings.TrimSpace(vips)) {
		t.Fatalf("unexpected CGO response %q", vips)
	}
}

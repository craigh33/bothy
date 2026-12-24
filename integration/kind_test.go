//go:build integration

package integration

import (
	"encoding/json"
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
	var list []struct {
		ID, Path, Phase string
		Ready, Total    int
	}
	if err := json.Unmarshal([]byte(run(root, binary, "list", "--json")), &list); err != nil || len(list) != len(dirs) {
		t.Fatalf("workspaces: %+v, %v", list, err)
	}
	ids := map[string]string{}
	for _, row := range list {
		if row.ID == "" || row.Phase != "running" || row.Ready != 1 || row.Total != 1 {
			t.Fatalf("unexpected readiness: %+v", row)
		}
		ids[filepath.Dir(row.Path)] = row.ID
	}
	for i, dir := range dirs {
		var ports map[string]string
		if err := json.Unmarshal([]byte(run(root, binary, "ports", "-w", ids[dir], "--json")), &ports); err != nil || ports["web:80"] != addresses[i] {
			t.Fatalf("ports for %s: %v, %v", dir, ports, err)
		}
	}
	if err := os.WriteFile(filepath.Join(dirs[0], "bothy.local.yaml"), []byte("projects: {web: {connect: [mysql]}}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	run(dirs[0], binary, "up", "--runtime", "kind", "-e", "preview")
	var services []struct {
		Name, Source, Status string
		Ready, Restarts      int
		Usage                *struct {
			CPUMillicores   *float64
			WorkingSetBytes uint64
		}
	}
	if err := json.Unmarshal([]byte(run(dirs[0], binary, "status", "-e", "preview", "--json")), &services); err != nil || len(services) != 2 {
		t.Fatalf("connected services: %+v, %v", services, err)
	}
	if db := services[0]; db.Name != "mysql" || db.Source != "add-on" || db.Status != "Ready" || db.Restarts != 0 {
		t.Fatalf("managed MySQL startup: %+v", db)
	}
	if web := services[1]; web.Name != "web" || web.Ready != 1 {
		t.Fatalf("connected application startup: %+v", web)
	}
	if services[1].Usage != nil {
		t.Fatal("ordinary status should not query metrics")
	}
	for attempt := 1; ; attempt++ {
		services = nil
		if err := json.Unmarshal([]byte(run(dirs[0], binary, "status", "-e", "preview", "--metrics", "--json")), &services); err != nil || len(services) != 2 {
			t.Fatalf("metrics: %+v, %v", services, err)
		}
		if sample := services[1].Usage; sample != nil && sample.CPUMillicores != nil && sample.WorkingSetBytes > 0 {
			break
		}
		if attempt == 30 {
			t.Fatal("no sample for web")
		}
		time.Sleep(time.Second)
	}
	var preview map[string]string
	if err := json.Unmarshal([]byte(run(dirs[0], binary, "ports", "-e", "preview", "--repair", "--json")), &preview); err != nil {
		t.Fatal(err)
	}
	address := preview["web:80"]
	if address == "" || address == addresses[0] || address == addresses[1] {
		t.Fatal("named workspace port collision", preview)
	}
	check(address)
	check(addresses[0])
	run(dirs[0], binary, "down", "-e", "preview")
	check(addresses[0])
	if err := os.Rename(filepath.Join(dirs[0], "bothy.yaml"), filepath.Join(dirs[0], "moved.yaml")); err != nil {
		t.Fatal(err)
	}
	run(root, binary, "down", "-w", ids[dirs[0]])
	check(addresses[1])
	run(dirs[1], binary, "down")
	welcome := filepath.Join(root, "examples", "welcome")
	run(welcome, binary, "up", "--runtime", "kind")
	var demo map[string]string
	if err := json.Unmarshal([]byte(run(welcome, binary, "ports", "--json")), &demo); err != nil {
		t.Fatal(err)
	}
	sent, err := client.Post("http://"+demo["api:8080"]+"/welcome", "text/plain", nil)
	if err != nil {
		t.Fatal(err)
	}
	sent.Body.Close()
	if sent.StatusCode != http.StatusOK {
		t.Fatal(sent.Status)
	}
	inbox, err := client.Get("http://" + demo["mailpit:8025"] + "/api/v1/messages")
	if err != nil {
		t.Fatal(err)
	}
	messages, err := io.ReadAll(inbox.Body)
	inbox.Body.Close()
	if err != nil || !strings.Contains(string(messages), "Welcome to Bothy") {
		t.Fatalf("welcome inbox: %s, %v", messages, err)
	}
	run(welcome, binary, "down")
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

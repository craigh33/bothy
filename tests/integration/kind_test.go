//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"testing"
	"time"
)

type kindSuite struct {
	root, binary string
	client       *http.Client
}

type workspaceSummary struct {
	ID    string `json:"id"`
	Path  string `json:"path"`
	Phase string `json:"phase"`
	Ready int    `json:"ready"`
	Total int    `json:"total"`
}

func TestKind(t *testing.T) {
	if os.Getenv("CLUSTER_NAME") != "bothy-local" || os.Getenv("RUNNER_TEMP") == "" {
		t.Skip("requires a disposable Kind runner")
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	k := kindSuite{
		root:   root,
		binary: filepath.Join(os.Getenv("RUNNER_TEMP"), "bothy"),
		client: &http.Client{Timeout: 3 * time.Second},
	}
	t.Run("workspaces", k.workspaces)
	t.Run("existing", k.existing)
	t.Run("profiles", k.profiles)
	t.Run("watch-config", k.watchConfig)
	t.Run("dashboard-lifecycle", k.dashboardLifecycle)
	t.Run("cloud", k.cloud)
	k.welcome(t)
	t.Run("helm", k.helm)
	t.Run("postgis", k.postgis)
	k.checkout(t)
}

func runKind(t *testing.T, dir string, args ...string) string {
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

func (k kindSuite) checkNginx(t *testing.T, address string) {
	t.Helper()
	for range 15 {
		r, err := k.client.Get("http://" + address + "/")
		if err == nil {
			body, err := io.ReadAll(r.Body)
			_ = r.Body.Close()
			if err == nil && strings.Contains(string(body), "Welcome to nginx") {
				return
			}
		}
		time.Sleep(time.Second)
	}
	t.Fatalf("no Nginx response at %s", address)
}

func (k kindSuite) workspaces(t *testing.T) {
	dirs := []string{filepath.Join(t.TempDir(), "shop"), filepath.Join(t.TempDir(), "shop")}
	var addresses []string
	for _, dir := range dirs {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		runKind(t, dir, k.binary, "init")
		runKind(t, dir, k.binary, "up", "--runtime", "kind")
		runKind(t, dir, k.binary, "wait", "--json", "--timeout", "45s")
		fields := strings.Fields(runKind(t, dir, k.binary, "ports"))
		if len(fields) != 2 || fields[0] != "web:80" {
			t.Fatal(fields)
		}
		addresses = append(addresses, fields[1])
		k.checkNginx(t, fields[1])
	}
	if addresses[0] == addresses[1] {
		t.Fatal("workspace ports collided")
	}
	ids := k.workspaceIDs(t, dirs, addresses)
	k.preview(t, dirs[0], addresses)
	t.Setenv("KUBECONFIG", filepath.Join(os.Getenv("BOTHY_HOME"), "clusters", "kind-bothy-local.kubeconfig"))
	first := k.shopData(t, dirs[0], ids[dirs[0]], "first")
	second := k.shopData(t, dirs[1], ids[dirs[1]], "second")
	if first == second {
		t.Fatal("same-name shops share credentials")
	}
	if err := os.Rename(filepath.Join(dirs[0], "bothy.yaml"), filepath.Join(dirs[0], "moved.yaml")); err != nil {
		t.Fatal(err)
	}
	runKind(t, k.root, k.binary, "down", "-w", ids[dirs[0]])
	k.checkNginx(t, addresses[1])
	query := "SELECT value FROM proof"
	data := runKind(t, dirs[1], "kubectl", "-n", "bothy-"+ids[dirs[1]], "exec",
		"deployment/postgres", "--", "psql", "-U", "postgres", "-Atc", query)
	if strings.TrimSpace(data) != "second" {
		t.Fatal("stopping the first checkout changed the second database")
	}
	runKind(t, dirs[1], k.binary, "down")
}

func (k kindSuite) shopData(t *testing.T, dir, id, value string) string {
	t.Helper()
	const spec = "projects: {web: {connect: [postgres]}}\n"
	if err := os.WriteFile(filepath.Join(dir, "bothy.local.yaml"), []byte(spec), 0600); err != nil {
		t.Fatal(err)
	}
	runKind(t, dir, k.binary, "up")
	ns := "bothy-" + id
	query := "CREATE TABLE proof (value text); INSERT INTO proof VALUES ('" + value + "')"
	runKind(t, dir, "kubectl", "-n", ns, "exec", "deployment/postgres", "--",
		"psql", "-U", "postgres", "-v", "ON_ERROR_STOP=1", "-c", query)
	key := runKind(t, dir, "kubectl", "-n", ns, "get", "secret/bothy-database", "-o", "jsonpath={.data.PGPASSWORD}")
	if key == "" {
		t.Fatal("missing PostgreSQL credentials")
	}
	return key
}

func (k kindSuite) workspaceIDs(t *testing.T, dirs, addresses []string) map[string]string {
	t.Helper()
	var list []workspaceSummary
	if err := json.Unmarshal(
		[]byte(runKind(t, k.root, k.binary, "list", "--json")),
		&list,
	); err != nil ||
		len(list) != len(dirs) {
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
		if err := json.Unmarshal(
			[]byte(runKind(t, k.root, k.binary, "ports", "-w", ids[dir], "--json")),
			&ports,
		); err != nil ||
			ports["web:80"] != addresses[i] {
			t.Fatalf("ports for %s: %v, %v", dir, ports, err)
		}
	}
	return ids
}

func (k kindSuite) preview(t *testing.T, dir string, addresses []string) {
	if err := os.WriteFile(
		filepath.Join(dir, "bothy.local.yaml"),
		[]byte("projects: {web: {connect: [mysql]}}\n"),
		0600,
	); err != nil {
		t.Fatal(err)
	}
	runKind(t, dir, k.binary, "up", "--runtime", "kind", "-e", "preview")
	k.previewStatus(t, dir)
	var preview map[string]string
	if err := json.Unmarshal(
		[]byte(runKind(t, dir, k.binary, "ports", "-e", "preview", "--repair", "--json")),
		&preview,
	); err != nil {
		t.Fatal(err)
	}
	address := preview["web:80"]
	if address == "" || address == addresses[0] || address == addresses[1] {
		t.Fatal("named workspace port collision", preview)
	}
	k.checkNginx(t, address)
	k.checkNginx(t, addresses[0])
	runKind(t, dir, k.binary, "down", "-e", "preview")
	k.checkNginx(t, addresses[0])
}

func (k kindSuite) previewStatus(t *testing.T, dir string) {
	var services []struct {
		Name     string `json:"name"`
		Source   string `json:"source"`
		Status   string `json:"status"`
		Ready    int    `json:"ready"`
		Restarts int    `json:"restarts"`
		Usage    *struct {
			CPUMillicores   *float64 `json:"cpuMillicores"`
			WorkingSetBytes uint64   `json:"workingSetBytes"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(
		[]byte(runKind(t, dir, k.binary, "status", "-e", "preview", "--json")),
		&services,
	); err != nil ||
		len(services) != 2 {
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
		if err := json.Unmarshal(
			[]byte(runKind(t, dir, k.binary, "status", "-e", "preview", "--metrics", "--json")),
			&services,
		); err != nil ||
			len(services) != 2 {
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
}

func (k kindSuite) welcome(t *testing.T) {
	welcome := filepath.Join(k.root, "examples", "welcome")
	runKind(t, welcome, k.binary, "up", "--runtime", "kind")
	var demo map[string]string
	if err := json.Unmarshal([]byte(runKind(t, welcome, k.binary, "ports", "--json")), &demo); err != nil {
		t.Fatal(err)
	}
	k.checkPrivateURL(t, "mailpit.welcome.localhost")
	sent, err := k.client.Post("http://"+demo["api:8080"]+"/welcome", "text/plain", nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = sent.Body.Close()
	if sent.StatusCode != http.StatusOK {
		t.Fatal(sent.Status)
	}
	inbox, err := k.client.Get("http://" + demo["mailpit:8025"] + "/api/v1/messages")
	if err != nil {
		t.Fatal(err)
	}
	messages, err := io.ReadAll(inbox.Body)
	_ = inbox.Body.Close()
	if err != nil || !strings.Contains(string(messages), "Welcome to Bothy") {
		t.Fatalf("welcome inbox: %s, %v", messages, err)
	}
	runKind(t, welcome, k.binary, "down")
}

func (k kindSuite) namespace(t *testing.T, dir string) string {
	t.Helper()
	var list []workspaceSummary
	if err := json.Unmarshal([]byte(runKind(t, dir, k.binary, "list", "--json")), &list); err != nil {
		t.Fatal(err)
	}
	for _, row := range list {
		if filepath.Dir(row.Path) == dir {
			return "bothy-" + row.ID
		}
	}
	t.Fatalf("missing workspace for %s", dir)
	return ""
}

func (k kindSuite) helm(t *testing.T) {
	dir := copyHelmExample(t, k.root)
	if err := os.WriteFile(
		filepath.Join(dir, "bothy.local.yaml"),
		[]byte("projects: {web: {context: ./site, httpPort: 80}}\n"),
		0600,
	); err != nil {
		t.Fatal(err)
	}
	runKind(t, dir, k.binary, "up", "--runtime", "kind")
	var ports map[string]string
	if err := json.Unmarshal([]byte(runKind(t, dir, k.binary, "ports", "--json")), &ports); err != nil {
		t.Fatal(err)
	}
	k.checkNginx(t, ports["web:80"])
	namespace := k.namespace(t, dir)
	k.checkPrivateURL(t, "web.shop."+strings.TrimPrefix(namespace, "bothy-")+".localhost")
	t.Setenv("KUBECONFIG", filepath.Join(os.Getenv("BOTHY_HOME"), "clusters", "kind-bothy-local.kubeconfig"))
	if names := runKind(t, dir, "helm", "list", "-n", namespace, "-q"); strings.TrimSpace(names) != "web" {
		t.Fatal(names)
	}
	runKind(t, dir, k.binary, "up")
	revision := runKind(t, dir, "helm", "list", "-n", namespace, "-o", "json")
	if !strings.Contains(revision, `"revision":"2"`) {
		t.Fatal(revision)
	}
	k.watchHelm(t, dir, namespace, ports["web:80"])
	runKind(t, dir, k.binary, "down")
	if names := runKind(t, dir, "helm", "list", "-n", namespace, "-q"); strings.TrimSpace(names) != "" {
		t.Fatal(names)
	}
}

func (k kindSuite) watchHelm(t *testing.T, dir, namespace, address string) {
	watch := exec.Command(k.binary, "dev", "web")
	watch.Dir = dir
	watch.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	log, err := os.Create(filepath.Join(t.TempDir(), "dev.log"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := log.Close(); err != nil {
			t.Error(err)
		}
	}()
	watch.Stdout, watch.Stderr = log, log
	if err := watch.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if watch.ProcessState == nil {
			_ = syscall.Kill(-watch.Process.Pid, syscall.SIGINT)
			_ = watch.Wait()
		}
	}()
	k.waitForLocalImage(t, address, log.Name())
	runKind(t, dir, k.binary, "wait", "--timeout", "60s", "--json")
	k.checkPrivateURL(t, "web.shop."+strings.TrimPrefix(namespace, "bothy-")+".localhost")
	if err := os.WriteFile(filepath.Join(dir, "values/local.yaml"), []byte("replicaCount: 2\n"), 0600); err != nil {
		t.Fatal(err)
	}
	waitForScale(t, dir, namespace, log.Name())
	runKind(t, dir, k.binary, "wait", "--timeout", "60s", "--json")
	k.checkPrivateURL(t, "web.shop."+strings.TrimPrefix(namespace, "bothy-")+".localhost")
	if err := syscall.Kill(-watch.Process.Pid, syscall.SIGINT); err != nil {
		t.Fatal(err)
	}
	if err := watch.Wait(); err != nil {
		t.Fatal(err)
	}
}

func (k kindSuite) waitForLocalImage(t *testing.T, address, logfile string) {
	t.Helper()
	for attempt := 0; ; attempt++ {
		resp, err := k.client.Get("http://" + address + "/")
		if err == nil {
			body, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			out, _ := os.ReadFile(logfile)
			if strings.Contains(string(body), "Hello from Bothy") &&
				strings.Contains(string(out), "Watching for changes") {
				break
			}
		}
		if attempt == 90 {
			out, _ := os.ReadFile(logfile)
			t.Fatalf("web did not switch to the local image: %s", out)
		}
		time.Sleep(time.Second)
	}
}

func waitForScale(t *testing.T, dir, namespace, logfile string) {
	t.Helper()
	for attempt := 0; ; attempt++ {
		replicas := runKind(
			t,
			dir,
			"kubectl",
			"-n",
			namespace,
			"get",
			"deployment",
			"web-site",
			"-o",
			"jsonpath={.status.readyReplicas}",
		)
		if replicas == "2" {
			break
		}
		if attempt == 40 {
			out, _ := os.ReadFile(logfile)
			t.Fatalf("values change did not scale web-site: %s", out)
		}
		time.Sleep(time.Second)
	}
}

func (k kindSuite) checkout(t *testing.T) {
	t.Setenv("KUBECONFIG", filepath.Join(k.root, ".bothy/kind-bothy-local.kubeconfig"))
	runKind(t, k.root, "make", "setup", "DEV_CONFIG=examples/checkout/smoke.yaml")
	t.Run("postgres", k.postgres)
	runKind(t, k.root, "make", "run", "DEV_CONFIG=examples/checkout/smoke.yaml")
	runKind(t, k.root, "kubectl", "-n", "bothy", "wait", "--for=condition=complete", "job/prepare", "--timeout=60s")
	page := k.waitForService(t, "web", "site:80")
	if !strings.Contains(page, "Hello from Bothy") {
		t.Fatal(page)
	}
	runKind(t, k.root, "make", "run", "DEV_CONFIG=examples/checkout/cgo.yaml")
	vips := k.waitForService(t, "site", "vips:8080")
	if !regexp.MustCompile(`^libvips [0-9]+\.[0-9]+\.[0-9]+$`).MatchString(strings.TrimSpace(vips)) {
		t.Fatalf("unexpected CGO response %q", vips)
	}
}

func (k kindSuite) waitForService(t *testing.T, source, address string) string {
	t.Helper()
	const attempts = 6
	for i := range attempts {
		if i > 0 {
			time.Sleep(time.Second)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
		cmd := exec.CommandContext(ctx, "kubectl", "-n", "bothy", "exec", "deployment/"+source,
			"--", "wget", "-T", "3", "-qO-", "http://"+address)
		cmd.Dir = k.root
		out, err := cmd.CombinedOutput()
		cancel()
		if err == nil {
			return string(out)
		}
		t.Logf("%s to %s, attempt %d: %v: %s", source, address, i+1, err, out)
	}
	t.Fatalf("%s could not reach %s after %d attempts", source, address, attempts)
	return ""
}

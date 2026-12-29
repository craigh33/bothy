//go:build integration

package integration

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

type serviceSetting struct {
	Name     string `json:"name"`
	Enabled  bool   `json:"enabled"`
	Override string `json:"override"`
	Source   string `json:"source"`
}

func checkServices(t *testing.T, dir, bin string, api, web serviceSetting, flags ...string) {
	t.Helper()
	args := append([]string{bin, "services", "--json"}, flags...)
	var rows []serviceSetting
	if err := json.Unmarshal([]byte(runKind(t, dir, args...)), &rows); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(rows, []serviceSetting{api, web}) {
		t.Fatalf("services %v: got %+v, want %+v and %+v", flags, rows, api, web)
	}
}

func TestServiceSwitches(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "bothy")
	runKind(t, "../..", "go", "build", "-o", bin, "./cmd")
	t.Setenv("BOTHY_HOME", t.TempDir())
	t.Setenv("PATH", t.TempDir())
	dir := t.TempDir()
	const spec = `profiles: {full: ["*"]}
projects:
  web: {image: nginx:stable-alpine}
  api: {image: nginx:stable-alpine, context: .}
`
	if err := os.WriteFile(filepath.Join(dir, "bothy.yaml"), []byte(spec), 0600); err != nil {
		t.Fatal(err)
	}
	local := filepath.Join(dir, "bothy.local.yaml")
	if err := os.WriteFile(local, []byte("projects: {web: {deploy: false}}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	api := serviceSetting{"api", true, "default", "published"}
	web := serviceSetting{"web", false, "default", "none"}
	enabled := serviceSetting{"web", true, "enabled", "published"}
	disabled := serviceSetting{"api", false, "disabled", "none"}
	checkServices(t, dir, bin, api, web)
	runKind(t, dir, bin, "use", "local", "api")
	runKind(t, dir, bin, "enable", "web")
	runKind(t, dir, bin, "disable", "api")
	checkServices(t, dir, bin, disabled, enabled, "--profile", "full")
	checkServices(t, dir, bin, api, web, "-e", "preview")
	runKind(t, dir, bin, "disable", "api", "web", "-e", "preview")
	checkServices(t, dir, bin, disabled, serviceSetting{"web", false, "disabled", "none"}, "-e", "preview")
	bad := exec.Command(bin, "disable", "web", "missing")
	bad.Dir = dir
	if out, err := bad.CombinedOutput(); err == nil || !strings.Contains(string(out), "missing") {
		t.Fatalf("unknown service: %v %s", err, out)
	}
	checkServices(t, dir, bin, disabled, enabled)
	runKind(t, dir, bin, "services", "--reset", "api")
	api.Source = "local"
	checkServices(t, dir, bin, api, enabled)
	runKind(t, dir, bin, "services", "--reset")
	checkServices(t, dir, bin, api, web)
}

func (k kindSuite) watchConfig(t *testing.T) {
	dir := t.TempDir()
	const spec = `name: switches
projects:
  api: {image: nginx:stable-alpine, ports: [{port: 80}]}
  web:
    image: nginx:stable-alpine
    overlay: ./deploy
    devPatch: {deployment: web, container: storefront}
    env: {MODE: development}
`
	if err := os.CopyFS(dir, os.DirFS(filepath.Join(k.root, "examples/overlay"))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bothy.yaml"), []byte(spec), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KUBECONFIG", filepath.Join(os.Getenv("BOTHY_HOME"), "clusters", "kind-bothy-local.kubeconfig"))
	t.Cleanup(func() { runKind(t, dir, k.binary, "down") })
	runKind(t, dir, k.binary, "up", "--runtime", "kind", "--published")
	namespace := k.namespace(t, dir)
	verify := func() {
		t.Helper()
		for container, want := range map[string]string{"storefront": "development", "observer": "observer"} {
			got := runKind(
				t,
				dir,
				"kubectl",
				"-n",
				namespace,
				"exec",
				"deployment/web",
				"-c",
				container,
				"--",
				"printenv",
				"MODE",
			)
			if strings.TrimSpace(got) != want {
				t.Fatalf("%s MODE = %q, want %q", container, got, want)
			}
		}
	}
	verify()
	log, done := k.startWatch(t, dir, "--watch-config", "--published")
	waitForWatch(t, log, done, "Watching for changes", 0)
	k.switchAPI(t, dir, namespace, log, done)
	verify()
}

func (k kindSuite) startWatch(t *testing.T, dir string, args ...string) (string, <-chan struct{}) {
	t.Helper()
	t.Setenv("KUBECONFIG", filepath.Join(os.Getenv("BOTHY_HOME"), "clusters", "kind-bothy-local.kubeconfig"))
	log, err := os.Create(filepath.Join(t.TempDir(), "watch.log"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := log.Close(); err != nil {
			t.Error(err)
		}
	})
	watch := exec.Command(k.binary, append([]string{"dev", "--runtime", "kind"}, args...)...)
	watch.Dir, watch.Stdout, watch.Stderr = dir, log, log
	watch.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := watch.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	var result error
	go func() {
		result = watch.Wait()
		close(done)
	}()
	t.Cleanup(func() {
		select {
		case <-done:
			t.Errorf("watch exited before interrupt: %v", result)
			return
		default:
		}
		if err := watch.Process.Signal(os.Interrupt); err != nil {
			t.Error(err)
		}
		select {
		case <-done:
			if result != nil {
				t.Errorf("watch failed on interrupt: %v", result)
			}
		case <-time.After(45 * time.Second):
			_ = syscall.Kill(-watch.Process.Pid, syscall.SIGKILL)
			<-done
			t.Error("watch did not stop after interrupt")
		}
	})
	return log.Name(), done
}

func (k kindSuite) switchAPI(t *testing.T, dir, namespace, log string, done <-chan struct{}) {
	get := []string{"kubectl", "-n", namespace, "get", "deployment/api", "-o", "jsonpath={.metadata.uid}"}
	uid := runKind(t, dir, get...)
	local := filepath.Join(dir, "bothy.local.yaml")
	if err := os.WriteFile(local, []byte("projects: [\n"), 0600); err != nil {
		t.Fatal(err)
	}
	offset := waitForWatch(t, log, done, "Config reload skipped", 0)
	if uid == "" || runKind(t, dir, get...) != uid {
		t.Fatal("invalid override replaced api")
	}
	if err := os.Remove(local); err != nil {
		t.Fatal(err)
	}
	runKind(t, dir, k.binary, "disable", "api")
	offset = waitForWatch(t, log, done, "Reloading workspace", offset)
	offset = waitForWatch(t, log, done, "Watching for changes", offset)
	out := runKind(
		t,
		dir,
		"kubectl",
		"-n",
		namespace,
		"get",
		"deployment/api",
		"service/api",
		"--ignore-not-found",
		"-o",
		"name",
	)
	if strings.TrimSpace(out) != "" {
		t.Fatalf("disabled api retained %s", out)
	}
	runKind(t, dir, "kubectl", "-n", namespace, "rollout", "status", "deployment/web", "--timeout=30s")

	getWeb := []string{"kubectl", "-n", namespace, "get", "deployment/web", "-o", "jsonpath={.metadata.uid}"}
	webUID := runKind(t, dir, getWeb...)
	k.enableAPIFromDashboard(t, dir)
	checkServices(t, dir, k.binary,
		serviceSetting{"api", true, "enabled", "published"},
		serviceSetting{"web", true, "default", "published"},
	)
	offset = waitForWatch(t, log, done, "Reloading workspace", offset)
	waitForWatch(t, log, done, "Watching for changes", offset)
	runKind(t, dir, "kubectl", "-n", namespace, "get", "service/api", "-o", "name")
	for _, app := range []string{"api", "web"} {
		runKind(t, dir, "kubectl", "-n", namespace, "rollout", "status", "deployment/"+app, "--timeout=30s")
	}
	if webUID == "" || runKind(t, dir, getWeb...) != webUID {
		t.Fatal("restoring api replaced the web deployment")
	}
}

func waitForWatch(t *testing.T, path string, done <-chan struct{}, marker string, offset int) int {
	t.Helper()
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	deadline := time.After(90 * time.Second)
	for {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if index := strings.Index(string(data[offset:]), marker); index >= 0 {
			return offset + index + len(marker)
		}
		select {
		case <-tick.C:
		case <-done:
			t.Fatalf("watch exited before %q: %s", marker, data)
		case <-deadline:
			t.Fatalf("timed out awaiting %q: %s", marker, data)
		}
	}
}

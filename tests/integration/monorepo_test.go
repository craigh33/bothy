//go:build integration

package integration

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/craigh33/bothy/internal/app"
	desktop "github.com/craigh33/bothy/internal/desktop/viewmodel/workspace"
	"github.com/craigh33/bothy/internal/host/store"
	"github.com/craigh33/bothy/internal/project/config"
	"github.com/craigh33/bothy/internal/workspace"
)

func shopCheckout(t *testing.T, root string, team bool) string {
	t.Helper()
	worktree, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(worktree, "monorepo")
	if err = os.CopyFS(
		filepath.Join(worktree, "linked/api"),
		os.DirFS(filepath.Join(root, "examples/linked/api")),
	); err != nil {
		t.Fatal(err)
	}
	if err = os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{"bothy.yaml": "bothy.yaml", "builds.json": "builds.json"}
	if team {
		files["team.yaml"] = "bothy.local.yaml"
	}
	for source, name := range files {
		data, err := os.ReadFile(filepath.Join(root, "examples/monorepo", source))
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestMixedWorkspace(t *testing.T) {
	bin := os.Getenv("BOTHY_TEST_CLI")
	if bin == "" {
		bin = filepath.Join(t.TempDir(), "bothy")
		runKind(t, "../..", "go", "build", "-o", bin, "./cmd")
	}
	t.Setenv("PATH", t.TempDir())
	for _, mode := range []string{"local", "team"} {
		t.Run(mode, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("BOTHY_HOME", home)
			dir := shopCheckout(t, "../..", mode == "team")
			var plan workspace.LaunchPlan
			raw := runKind(t, dir, bin, "plan", "--runtime", "kind", "--json")
			if err := json.Unmarshal([]byte(raw), &plan); err != nil ||
				len(plan.Services) != 3 || len(plan.Blockers) != 0 {
				t.Fatal(raw, err)
			}
			api, payments, worker := plan.Services[0], plan.Services[1], plan.Services[2]
			if api.Name != "api" || api.Source != "local" ||
				payments.Name != "payments" || payments.Owner != config.OwnerLinked ||
				worker.Name != "worker" || worker.Source != "published" ||
				!strings.HasPrefix(worker.Image, "docker.io/library/mongo@sha256:") {
				t.Fatal(plan.Services)
			}
			wantDB := mode == "local"
			if slices.Contains(plan.Addons, "mongodb") != wantDB ||
				slices.Contains(plan.SecretRefs, "orders-client/uri") == wantDB {
				t.Fatal(plan.Addons, plan.SecretRefs)
			}
			w, err := app.Project(home, filepath.Join(dir, "bothy.yaml"), "")
			if err != nil {
				t.Fatal(err)
			}
			checkMixedClients(t, w, worker.Image)
		})
	}
}

func checkMixedClients(t *testing.T, w workspace.Workspace, image string) {
	t.Helper()
	w.State = workspace.State{
		Name: "shop", Path: w.File, Namespace: w.Namespace,
		Phase: "stopped", Cluster: "bothy-test", Runtime: "kind",
	}
	if err := store.Save(w.StatePath, w.State); err != nil {
		t.Fatal(err)
	}
	snapshot := app.Inspect(t.Context(), w, "payments", app.Overview)
	if snapshot.Err != nil || snapshot.SelectionErr != nil || snapshot.ExternalOwner("payments") != config.OwnerLinked {
		t.Fatal(snapshot.Err, snapshot.SelectionErr)
	}
	switches, err := app.OpenSelection(w)
	if err != nil || len(switches.Rows) != 2 || switches.Rows[0].Name != "api" || switches.Rows[1].Name != "worker" {
		t.Fatal("external service in switches", err)
	}
	rows := desktop.Rows(switches, snapshot)
	if len(rows) != 3 || rows[2].Name != "payments" || rows[2].Selection != -1 || rows[2].State != desktop.ReadOnly {
		t.Fatal(rows)
	}
	if !strings.Contains(strings.Join(desktop.Details(snapshot, "worker", app.Overview, ""), " "), image) {
		t.Fatal("missing selected digest")
	}
	for _, action := range []string{app.Restart, app.Shell, app.Source} {
		if _, err := app.Prepare(
			w,
			action,
			map[string]string{"service": "payments", "services": "payments", "mode": "local"},
		); err == nil || !strings.Contains(err.Error(), "owned by") {
			t.Fatalf("%s did not check linked ownership: %v", action, err)
		}
	}
}

func (k kindSuite) mixedMongo(t *testing.T, team mongoWorkspace) {
	dir := shopCheckout(t, k.root, false)
	source := os.Getenv("KUBECONFIG")
	file := readOnlyPayments(t, dir, source)
	identity := []string{
		"kubectl",
		"-n",
		"billing",
		"get",
		"deployment/payments",
		"-o",
		"jsonpath={.metadata.uid}/{.metadata.generation}",
	}
	before := runKind(t, dir, identity...)
	runKind(t, dir, k.binary, "attach", "payments", "--context", "team-dev", "--kubeconfig", file)
	t.Cleanup(func() { runKind(t, dir, k.binary, "detach", "payments") })
	runKind(t, dir, k.binary, "status", "payments")
	t.Run("cancel", func(t *testing.T) {
		t.Cleanup(func() { runKind(t, dir, k.binary, "down") })
		log, done := k.startWatch(t, dir, "dev", "--runtime", "kind", "api")
		waitForWatch(t, log, done, "Watching for changes", 0)
	})
	k.checkMixedLaunch(t, dir, true)
	runKind(t, dir, k.binary, "detach", "payments")
	if before == "" || runKind(t, dir, identity...) != before {
		t.Fatal("detach changed the team Deployment")
	}

	other := shopCheckout(t, k.root, true)
	id := workspace.ID(filepath.Join(other, "bothy.yaml"), "")
	ns := "bothy-" + id
	runKind(t, other, "kubectl", "create", "namespace", ns)
	runKind(t, other, "kubectl", "label", "namespace", ns, "bothy.dev/workspace="+id)
	uri := "mongodb://bothy:" + team.password + "@mongodb." + team.ns + ".svc:27017/app?authSource=app&replicaSet=bothy&directConnection=true"
	setMongoSecret(t, ns, "uri", uri)
	k.checkMixedLaunch(t, other, false)
	team.checkHost(t)
}

func (k kindSuite) checkMixedLaunch(t *testing.T, dir string, local bool) {
	t.Helper()
	runKind(t, dir, k.binary, "up", "--runtime", "kind")
	runKind(t, dir, k.binary, "wait", "--timeout", "90s", "--json")
	var ports map[string]string
	if err := json.Unmarshal([]byte(runKind(t, dir, k.binary, "ports", "--json")), &ports); err != nil {
		t.Fatal(err)
	}
	api := ports["api:8080"]
	if !strings.HasPrefix(api, "127.0.0.1:") {
		t.Fatal("missing API forward")
	}
	status := runKind(t, dir, "curl", "-fsS", "--max-time", "8", "-w", "%{http_code}", "http://"+api+"/")
	if status != "200" {
		t.Fatal("API did not return 200", status)
	}
	ns := "bothy-" + workspace.ID(filepath.Join(dir, "bothy.yaml"), "")
	images := runKind(
		t,
		dir,
		"kubectl",
		"-n",
		ns,
		"get",
		"deployment/api",
		"deployment/worker",
		"-o",
		"jsonpath={.items[*].spec.template.spec.containers[0].image}",
	)
	file := filepath.Join(dir, "bothy.yaml")
	cfg, err := config.Read(file, false)
	if err != nil {
		t.Fatal(err)
	}
	if err = cfg.Resolve(config.Options{File: file}); err != nil {
		t.Fatal(err)
	}
	deployed := strings.Fields(images)
	if len(deployed) != 2 || deployed[1] != cfg.Projects["worker"].Image || !strings.HasPrefix(deployed[0], "api:") {
		t.Fatal("unexpected API or worker images", images)
	}
	db := runKind(t, dir, "kubectl", "-n", ns, "get", "deployment/mongodb", "--ignore-not-found", "-o", "name")
	if (db != "") != local {
		t.Fatal("unexpected database provisioning")
	}
	runKind(t, dir, k.binary, "down")
}

// Use a dedicated Kind runner and a temporary client restricted to one Deployment.
func readOnlyPayments(t *testing.T, dir, source string) string {
	t.Helper()
	runKind(t, dir, "kubectl", "create", "namespace", "billing")
	runKind(t, dir, "kubectl", "-n", "billing", "create", "deployment", "payments", "--image=nginx:stable-alpine")
	runKind(t, dir, "kubectl", "-n", "billing", "rollout", "status", "deployment/payments", "--timeout=90s")
	runKind(
		t,
		dir,
		"kubectl",
		"-n",
		"billing",
		"create",
		"role",
		"payments-reader",
		"--verb=get",
		"--resource=deployments.apps",
		"--resource-name=payments",
	)
	runKind(
		t,
		dir,
		"kubectl",
		"-n",
		"billing",
		"create",
		"rolebinding",
		"payments-reader",
		"--role=payments-reader",
		"--user=shop-reader",
	)
	data, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	if yaml.Unmarshal(data, &cfg) != nil {
		t.Fatal("could not parse isolated Kind config")
	}
	users, _ := cfg["users"].([]any)
	if len(users) != 1 {
		t.Fatal("expected a dedicated Kind config")
	}
	entry, _ := users[0].(map[string]any)
	credentials, _ := entry["user"].(map[string]any)
	if credentials == nil {
		t.Fatal("missing Kind runner identity")
	}
	credentials["as"] = "shop-reader"
	data, err = yaml.Marshal(cfg)
	if err != nil {
		t.Fatal("could not prepare restricted Kind config")
	}
	file := filepath.Join(t.TempDir(), "reader.yaml")
	if err = os.WriteFile(file, data, 0600); err != nil {
		t.Fatal(err)
	}
	runKind(t, dir, "kubectl", "--kubeconfig", file, "config", "rename-context", "kind-bothy-local", "team-dev")
	auth := exec.CommandContext(t.Context(), "kubectl", "--kubeconfig", file, "--context", "team-dev",
		"-n", "billing", "auth", "can-i", "patch", "deployment/payments")
	if reply, err := auth.Output(); err == nil || strings.TrimSpace(string(reply)) != "no" {
		t.Fatal("expected a read-only Payments identity")
	}
	return file
}

package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/workspace"
	"github.com/craigh33/bothy/tests/mocks"
)

func TestAttemptFlags(t *testing.T) {
	for _, args := range [][]string{
		{"dev", "--attempt", "job"},
		{"up", "--attempt", "job"},
		{"up", "--attempt", "job", "--runtime", "kind", "--context", "team"},
		{"up", "--attempt", "job", "--agent", "--context", "team"},
		{"plan", "--attempt", "job", "--cluster", "local", "--context", "team"},
		{"plan", "--attempt", "job", "--context", "team", "-e", "another"},
		{"status", "--attempt", "job", "-w", "other"},
		{"ports", "--attempt", "job", "--repair"},
		{"wait", "--attempt", "job/2"},
		{"down", "--attempt", ""},
		{"down", "--attempt", "job-"},
		{"down", "--attempt", strings.Repeat("a", 37)},
	} {
		cmd := &invocation{}
		if err := cmd.parse(args[0], args[1:]); err == nil {
			t.Fatalf("accepted %v", args)
		}
	}
}

type runnerNamespace struct {
	Metadata struct {
		Name   string            `json:"name"`
		UID    string            `json:"uid"`
		Labels map[string]string `json:"labels"`
	} `json:"metadata"`
}

type runnerCluster struct {
	server     string
	namespaces map[string]*runnerNamespace
	launches   int
	deletes    [][]string
}

func (r *runnerCluster) query(c *exec.Cmd) (string, error) {
	switch {
	case c.Args[1] == "config":
		return `{"apiVersion":"v1","kind":"Config","current-context":"team","clusters":[{"name":"shared","cluster":{"server":"` + r.server + `"}}],"contexts":[{"name":"team","context":{"cluster":"shared"}}]}`, nil
	case slices.Contains(c.Args, "create"):
		var ns runnerNamespace
		if err := json.NewDecoder(c.Stdin).Decode(&ns); err != nil {
			return "", err
		}
		if r.namespaces[ns.Metadata.Name] != nil {
			return "", errors.New("namespace already exists")
		}
		ns.Metadata.UID = "uid-" + ns.Metadata.Name
		r.namespaces[ns.Metadata.Name] = &ns
		data, err := json.Marshal(ns)
		return string(data), err
	case slices.Contains(c.Args, "namespace"):
		data, err := json.Marshal(r.namespaces[c.Args[4]])
		return string(data), err
	}
	return "", errors.New("unexpected query: " + strings.Join(c.Args, " "))
}

func (r *runnerCluster) run(c *exec.Cmd) error {
	switch {
	case c.Args[0] == "skaffold":
		if !slices.ContainsFunc(c.Env, func(v string) bool {
			return strings.HasPrefix(v, "BOTHY_RUNNER=") && strings.Contains(v, "namespaceUID")
		}) {
			return errors.New("missing runner identity in Skaffold hook")
		}
		r.launches++
	case slices.Contains(c.Args, "delete"):
		r.deletes = append(r.deletes, c.Args)
	default:
		return errors.New("unexpected command: " + strings.Join(c.Args, " "))
	}
	return nil
}

func runnerCheckout(t *testing.T) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "bothy.yaml")
	if err := os.WriteFile(file, []byte("name: shop\nprojects: {web: {image: nginx}}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	file, err := filepath.EvalSymlinks(file)
	if err != nil {
		t.Fatal(err)
	}
	return file
}

func runnerFixture(t *testing.T) (App, *runnerCluster) {
	t.Helper()
	for key := range strings.FieldsSeq("BOTHY_CLUSTER_ID BOTHY_IMAGE_MODE BOTHY_CLUSTER_DIR KUBECONFIG EXPECTED_K8S_CONTEXT SELECTED_CLUSTER_NAME KIND_CLUSTER_NAME BOTHY_WORKSPACE BOTHY_CLUSTER BOTHY_IMAGE_BACKEND BOTHY_LOCAL_REGISTRY K8S_NAMESPACE BOTHY_ROOT DEV_SELECTION SKAFFOLD_KUBECONFIG SKAFFOLD_KUBE_CONTEXT SKAFFOLD_DEFAULT_REPO SKAFFOLD_PUSH HELM_KUBEAPISERVER HELM_KUBECONTEXT") {
		t.Setenv(key, os.Getenv(key))
	}
	tools := t.TempDir()
	t.Setenv("PATH", tools)
	t.Setenv("BOTHY_HOME", t.TempDir())
	for _, tool := range []string{"kubectl", "kustomize", "skaffold"} {
		if err := os.WriteFile(filepath.Join(tools, tool), nil, 0700); err != nil {
			t.Fatal(err)
		}
	}
	r := &runnerCluster{server: "https://example.invalid", namespaces: map[string]*runnerNamespace{}}
	return App{Commands: &mocks.MockRunner{OutputFunc: r.query, RunFunc: r.run}}, r
}

func previewAttempt(t *testing.T, home string, args []string) workspace.LaunchPlan {
	t.Helper()
	cmd := invocation{}
	if err := cmd.parse(actionPlan, append(args, "--json")); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := cmd.plan(home, "", &buf); err != nil {
		t.Fatal(err)
	}
	var plan workspace.LaunchPlan
	if err := json.Unmarshal(buf.Bytes(), &plan); err != nil {
		t.Fatal(err)
	}
	return plan
}

func TestRunnerAttempt(t *testing.T) {
	app, r := runnerFixture(t)
	file := runnerCheckout(t)
	var spaces []string
	for _, job := range []struct{ file, id string }{{file, "job-1"}, {file, "job-2"}, {runnerCheckout(t), "job-3"}} {
		home := t.TempDir()
		t.Setenv("BOTHY_HOME", home)
		args := []string{
			"-f",
			job.file,
			"--attempt",
			job.id,
			"--context",
			"team",
			"--kubeconfig",
			file + ".kube",
			"--published",
		}
		plan := previewAttempt(t, home, args)
		if plan.Attempt != job.id || plan.Environment != "ci-"+job.id || plan.Cluster != "team" ||
			plan.Namespace != "bothy-"+plan.ID ||
			slices.Contains(spaces, plan.Namespace) {
			t.Fatal(plan)
		}
		spaces = append(spaces, plan.Namespace)
		if err := app.Run(append([]string{"up"}, args...)); err != nil {
			t.Fatal(err)
		}
		ns := r.namespaces[plan.Namespace]
		if ns == nil || ns.Metadata.Labels["bothy.dev/attempt"] != job.id || ns.Metadata.Labels["bothy.dev/run"] == "" {
			t.Fatal(ns)
		}
		if err := app.Run([]string{"ports", "-f", job.file, "--attempt", job.id, "--json"}); err != nil {
			t.Fatal(err)
		}
		if err := app.Run(append([]string{"up"}, args...)); err == nil {
			t.Fatal("reused attempt")
		}
		t.Setenv("BOTHY_HOME", t.TempDir())
		if err := app.Run(
			append([]string{"up"}, args...),
		); err == nil ||
			!strings.Contains(err.Error(), "already exists") {
			t.Fatal("duplicate claim", err)
		}
	}
	if r.launches != 3 || len(r.namespaces) != 3 {
		t.Fatal(r)
	}
}

func TestRunnerCleanup(t *testing.T) {
	app, r := runnerFixture(t)
	file := runnerCheckout(t)
	if err := app.Run(
		[]string{
			"up",
			"-f",
			file,
			"--attempt",
			"42",
			"--context",
			"team",
			"--kubeconfig",
			file + ".kube",
			"--published",
		},
	); err != nil {
		t.Fatal(err)
	}
	owner := workspace.ID(file, "ci-42")
	ns := r.namespaces["bothy-"+owner]
	if ns == nil {
		t.Fatal("missing runner namespace")
	}
	uid := ns.Metadata.UID
	claim := ns.Metadata.Labels["bothy.dev/run"]
	down := []string{"down", "-f", file, "--attempt", "42"}
	ns.Metadata.UID = "replacement"
	for _, action := range []string{"wait", "status", "ports", "down"} {
		if err := app.Run(
			[]string{action, "-f", file, "--attempt", "42"},
		); err == nil ||
			!strings.Contains(err.Error(), "replaced") {
			t.Fatal(action, err)
		}
	}
	ns.Metadata.UID = uid
	ns.Metadata.Labels["bothy.dev/run"] = "other"
	if err := app.Run(down); err == nil {
		t.Fatal("accepted another claim")
	}
	ns.Metadata.Labels["bothy.dev/run"] = claim
	checkout := ns.Metadata.Labels["bothy.dev/checkout"]
	ns.Metadata.Labels["bothy.dev/checkout"] = "other"
	if err := app.Run(down); err == nil {
		t.Fatal("accepted another checkout")
	}
	ns.Metadata.Labels["bothy.dev/checkout"] = checkout
	server := r.server
	r.server = "https://replacement.invalid"
	if err := app.Run(down); err == nil {
		t.Fatal("accepted another cluster")
	}
	r.server = server
	if err := app.Run([]string{"down", "-f", file, "-e", "ci-42"}); err == nil {
		t.Fatal("attempt omitted")
	}
	if len(r.deletes) != 0 {
		t.Fatal(r.deletes)
	}
	if err := app.Run(down); err != nil {
		t.Fatal(err)
	}
	selector := "bothy.dev/workspace=" + owner + ",bothy.dev/attempt=42,bothy.dev/run=" + claim
	if len(r.deletes) != 1 || !slices.Contains(r.deletes[0], selector) ||
		!slices.Contains(r.deletes[0], ns.Metadata.Name) ||
		slices.Contains(r.deletes[0], "namespace") {
		t.Fatal(r.deletes)
	}
}

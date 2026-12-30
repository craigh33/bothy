//go:build integration

package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/workspace"
	"github.com/craigh33/bothy/internal/workspace/approval"
)

// Only the fixture binaries see a different account directory. The packaged
// CLI and the terminal-only grant flow remain unchanged.
func welcomeBinaries(t *testing.T, dir string) (string, string) {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	pkg := filepath.Join(root, "internal", "workspace", "approval")
	store := filepath.Join(pkg, "store.go")
	src, err := os.ReadFile(store)
	if err != nil {
		t.Fatal(err)
	}
	account := []byte(`filepath.Join(account.HomeDir, ".bothy-approvals")`)
	if bytes.Count(src, account) != 1 {
		t.Fatal("could not isolate account approvals")
	}
	temp := filepath.Join(dir, "store.go")
	path := strconv.Quote(filepath.Join(dir, "fixture-approvals"))
	if err = os.WriteFile(temp, bytes.Replace(src, account, []byte(path), 1), 0600); err != nil {
		t.Fatal(err)
	}
	fixture := filepath.Join(root, "tests/integration/testdata/welcome/grant_test.go")
	data, err := json.Marshal(map[string]map[string]string{"Replace": {
		store: temp, filepath.Join(pkg, "welcome_grant_test.go"): fixture,
	}})
	if err != nil {
		t.Fatal(err)
	}
	overlay := filepath.Join(dir, "overlay.json")
	if err = os.WriteFile(overlay, data, 0600); err != nil {
		t.Fatal(err)
	}
	bin, grant := filepath.Join(dir, "agent"), filepath.Join(dir, "grant.test")
	t.Setenv("CGO_ENABLED", "0")
	runKind(t, root, "go", "build", "-trimpath", "-buildvcs=false", "-overlay", overlay, "-o", bin, "./cmd")
	runKind(
		t,
		root,
		"go",
		"test",
		"-c",
		"-tags=integration",
		"-overlay="+overlay,
		"-o",
		grant,
		"./internal/workspace/approval",
	)
	return bin, grant
}

type welcomeProject struct {
	person, linked, agent, state string
}

func welcomeCheckout(t *testing.T) welcomeProject {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	agent, grant := welcomeBinaries(t, dir)
	p := welcomeProject{
		person: filepath.Join(dir, "person"), linked: filepath.Join(dir, "linked"),
		agent: agent, state: filepath.Join(dir, "state"),
	}
	for _, variable := range os.Environ() {
		key, _, _ := strings.Cut(variable, "=")
		switch key {
		case "PATH", "TMPDIR", "LANG", "CLUSTER_NAME":
		default:
			t.Setenv(key, "")
			if err = os.Unsetenv(key); err != nil {
				t.Fatal(err)
			}
		}
	}
	t.Setenv("HOME", t.TempDir())
	t.Setenv("BOTHY_HOME", p.state)
	t.Setenv("KUBECONFIG", filepath.Join(dir, "empty.yaml"))
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	if err = os.MkdirAll(filepath.Join(p.person, "api"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"bothy.yaml", "api/Dockerfile", "api/go.mod", "api/main.go"} {
		data, readErr := os.ReadFile(filepath.Join("../../examples/welcome", file))
		if readErr != nil {
			t.Fatal(readErr)
		}
		if err = os.WriteFile(filepath.Join(p.person, file), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	runKind(t, p.person, "git", "init", "-q")
	runKind(t, p.person, "git", "add", ".")
	runKind(t, p.person, "git", "-c", "user.name=Test", "-c", "user.email=test@example.org", "commit", "-qm", "welcome")
	runKind(t, p.person, "git", "worktree", "add", "--detach", p.linked, "HEAD")
	p.denied(t, "up", "--runtime", "kind")
	if _, err = os.Stat(p.state); !os.IsNotExist(err) {
		t.Fatal("unapproved launch wrote workspace state", err)
	}
	runKind(t, dir, grant, "-test.run=^TestWelcomeGrant$")
	var status approval.Review
	data := runKind(t, p.linked, agent, "trust", "status", "--runtime", "kind", "--json")
	if err = json.Unmarshal([]byte(data), &status); err != nil || !status.Approved {
		t.Fatal("expected approval in the linked worktree", status.Reason, err)
	}
	return p
}

func (p welcomeProject) denied(t *testing.T, args ...string) {
	t.Helper()
	cmd := exec.Command(p.agent, append(args, "--agent")...)
	cmd.Dir = p.linked
	cmd.Env = append(cmd.Environ(), "PATH="+t.TempDir())
	if out, err := cmd.CombinedOutput(); err == nil || !bytes.Contains(out, []byte("no local approval")) {
		t.Fatalf("expected unapproved agent denial: %s, %v", out, err)
	}
}

func TestWelcomeApproval(t *testing.T) {
	p := welcomeCheckout(t)
	runKind(t, p.person, p.agent, "trust", "revoke")
	p.denied(t, "up", "--runtime", "kind")
}

func (k kindSuite) welcome(t *testing.T) {
	p := welcomeCheckout(t)
	runKind(t, p.person, k.binary, "doctor", "--runtime", "kind")
	runKind(t, p.person, k.binary, "up", "--runtime", "kind")
	stopped := false
	t.Cleanup(func() {
		if !stopped {
			runKind(t, p.person, k.binary, "down")
		}
	})
	w, err := app.Project(p.state, filepath.Join(p.person, "bothy.yaml"), "")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if report, waitErr := app.Wait(ctx, w); !errors.Is(waitErr, context.Canceled) || report.Outcome != "cancelled" {
		t.Fatal("unexpected cancellation", report, waitErr)
	}
	expired := exec.Command(k.binary, "wait", "--timeout", "1ns", "--json")
	expired.Dir = p.person
	var report app.Readiness
	out, err := expired.Output()
	if err == nil || json.Unmarshal(out, &report) != nil || report.Outcome != "timeout" ||
		report.Namespace != w.Namespace {
		t.Fatalf("expected timeout in %s, got %s (%v)", w.Namespace, out, err)
	}
	runKind(t, p.person, k.binary, "wait", "--timeout", "90s", "--json")
	k.checkPrivateURL(t, "mailpit.welcome.localhost")
	person := k.welcomeEmail(t, p.person, k.binary)
	runKind(t, p.linked, p.agent, "up", "--runtime", "kind", "--agent")
	t.Cleanup(func() { runKind(t, p.linked, k.binary, "down") })
	runKind(t, p.linked, p.agent, "wait", "--timeout", "90s", "--json", "--agent")
	linked, err := app.Project(p.state, filepath.Join(p.linked, "bothy.yaml"), "")
	if err != nil || linked.Namespace == w.Namespace || linked.State.ApprovalID == "" || w.State.ApprovalID != "" {
		t.Fatal("expected an independent approved launch in the linked worktree", err)
	}
	agent := k.welcomeEmail(t, p.linked, p.agent, "--agent")
	if person["api:8080"] == agent["api:8080"] || person["mailpit:8025"] == agent["mailpit:8025"] {
		t.Fatal("worktrees share a forward")
	}
	client := app.Client{Home: p.state, Binary: k.binary}
	stop := workspace.Transition{
		Action: workspace.Stop, State: w.State, Namespace: w.Namespace, File: w.File, ReviewID: w.ReviewID(),
	}
	if err = client.Transition(stop); err != nil {
		t.Fatal(err)
	}
	if current, openErr := app.Open(w); openErr != nil || current.State.Phase != "stopped" {
		t.Fatal("first workspace did not stop", current.State.Phase, openErr)
	}
	stopped = true
	runKind(t, p.linked, p.agent, "wait", "--timeout", "90s", "--json", "--agent")
	runKind(t, p.person, p.agent, "trust", "revoke")
	p.denied(t, "down")
	runKind(t, p.linked, k.binary, "wait", "--timeout", "90s", "--json")
}

func (k kindSuite) welcomeEmail(t *testing.T, dir, binary string, flags ...string) map[string]string {
	t.Helper()
	var ports map[string]string
	data := runKind(t, dir, append([]string{binary, "ports", "--json"}, flags...)...)
	if err := json.Unmarshal([]byte(data), &ports); err != nil {
		t.Fatal(err)
	}
	sent, err := k.client.Post("http://"+ports["api:8080"]+"/welcome", "text/plain", nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = sent.Body.Close()
	if sent.StatusCode != http.StatusOK {
		t.Fatal(sent.Status)
	}
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); {
		inbox, getErr := k.client.Get("http://" + ports["mailpit:8025"] + "/api/v1/messages")
		if getErr != nil {
			t.Fatal(getErr)
		}
		var mail struct {
			Messages []struct {
				Subject string `json:"Subject"`
			} `json:"messages"`
		}
		err = json.NewDecoder(inbox.Body).Decode(&mail)
		_ = inbox.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		if len(mail.Messages) == 1 && mail.Messages[0].Subject == "Welcome to Bothy" {
			return ports
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("Mailpit did not receive one welcome email")
	return nil
}

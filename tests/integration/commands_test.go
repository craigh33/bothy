//go:build integration

package integration

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/cloud/ministack"
	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/deploy/images"
	"github.com/craigh33/bothy/internal/deploy/stack"
	"github.com/craigh33/bothy/internal/host/command"
	"github.com/craigh33/bothy/internal/workspace"
)

// Stand-ins for the command-line tools record the exact calls made by the
// cluster and builder code without ever contacting a local runtime.
func TestMain(m *testing.M) {
	tool := filepath.Base(os.Args[0])
	if os.Getenv("BOTHY_FIXTURE") != "" && (tool == "aws" || slices.Contains(offlineTools(), tool)) {
		os.Exit(fixtureCommand(tool, strings.Join(os.Args[1:], " ")))
	}
	os.Exit(m.Run())
}

func fixtureCommand(tool, args string) int {
	f, err := os.OpenFile(os.Getenv("BOTHY_FIXTURE"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		return 20
	}
	if _, err := fmt.Fprintln(f, tool, args); err != nil {
		return 20
	}
	if err := f.Close(); err != nil {
		return 20
	}
	switch {
	case tool == "aws":
		return fixtureAWS(args)
	case args == "config view -o json":
		fmt.Fprintf(os.Stdout, `{"contexts":[{"name":"demo","context":{"cluster":"%s"}}]}`, os.Getenv("FAKE_CLUSTER"))
	case strings.Contains(args, "get namespace"):
		fmt.Fprint(os.Stdout, os.Getenv("FAKE_OWNER"))
	case strings.Contains(args, "get nodes"):
		fmt.Fprintln(os.Stdout, "node-a")
	case strings.Contains(args, "findmnt"):
		fmt.Fprintln(os.Stdout, "rw,relatime")
	case strings.Contains(args, "test -f"):
		return 1
	case strings.Contains(args, "cat /var/lib/kubelet"):
		fmt.Fprintln(os.Stdout, "imageMaximumGCAge: 24h")
	case strings.HasPrefix(args, "build ") && os.Getenv("FAIL_BUILD") == "1":
		return 23
	case strings.HasPrefix(args, "image push") && os.Getenv("FAIL_PUSH") == "1":
		return 31
	}
	return 0
}

func fixtureAWS(args string) int {
	if os.Getenv("AWS_PROFILE") != "" || os.Getenv("AWS_CONFIG_FILE") != os.DevNull ||
		os.Getenv("AWS_ACCESS_KEY_ID") != "test" ||
		!strings.HasPrefix(args, "--endpoint-url http://127.0.0.1:12345 ") {
		return 19
	}
	if !strings.Contains(args, "get-bucket-notification-configuration") {
		fmt.Fprintln(os.Stdout, "{}")
	}
	return 0
}

func TestCommands(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for _, tool := range []string{"container", "kubectl", "aws"} {
		if err = os.Symlink(exe, filepath.Join(dir, tool)); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)
	t.Setenv("FAKE_CLUSTER", "demo")
	t.Setenv("FAKE_OWNER", "another")
	for _, tc := range []struct {
		name         string
		fail         bool
		want, forbid string
	}{
		{"forwardExit", true, "port-forward", "delete"},
		{"unowned", true, "get namespace", "delete"},
		{"foreign", true, "config view", "cluster create"},
		{"reclaim", false, "container exec node-a sync -f /\ncontainer clean node-a", "restart kubelet"},
		{"build", false, "image push --scheme http registry/image", ""},
		{"buildFailure", true, "builder stop", "image push"},
		{"pushFailure", true, "image delete registry/image", ""},
		{"aws", false, "aws --endpoint-url http://127.0.0.1:12345", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := filepath.Join(dir, tc.name+".log")
			t.Setenv("BOTHY_FIXTURE", file)
			err := exerciseCommand(t, tc.name, dir)
			if (err != nil) != tc.fail {
				t.Fatalf("unexpected result: %v", err)
			}
			b, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			calls := string(b)
			if !strings.Contains(calls, tc.want) || tc.forbid != "" && strings.Contains(calls, tc.forbid) {
				t.Fatal(calls)
			}
			if strings.Contains(calls, "container build ") &&
				!strings.HasSuffix(
					calls,
					"container exec buildkit buildctl prune --all --keep-storage 20000\ncontainer clean buildkit\ncontainer builder stop\n",
				) {
				t.Fatal(calls)
			}
		})
	}
}

func exerciseCommand(t *testing.T, name, dir string) error {
	t.Helper()
	s := stack.Stack{
		Target: cluster.Target{
			Commands:  command.Executor{Stdout: os.Stdout, Stderr: os.Stderr},
			Cluster:   "demo",
			Context:   "demo",
			Backend:   "apple",
			Namespace: "bothy-app",
			Owner:     "mine",
		},
	}
	var err error
	switch name {
	case "forwardExit":
		t.Setenv("FAKE_OWNER", s.Owner)
		w := workspace.Workspace{
			Stack: s, DataDir: dir,
			State: workspace.State{
				Phase: "running",
				Ports: map[string]workspace.Binding{"api:80": {Local: 8080}},
			},
		}
		err = w.Operate("restart", []string{"api"})
		if err == nil || !strings.Contains(err.Error(), "exited before api:80 was ready") {
			t.Fatalf("early exit: %v", err)
		}
	case "unowned":
		err = s.Verify()
	case "foreign":
		t.Setenv("FAKE_CLUSTER", "other")
		err = s.Setup()
	case "reclaim":
		err = s.Reclaim()
	case "aws":
		t.Setenv("AWS_PROFILE", "unavailable")
		rules := map[string]any{}
		err = ministack.Client("http://127.0.0.1:12345").
			Call(&rules, "s3api", "get-bucket-notification-configuration", "--bucket", "demo")
	default:
		if name == "buildFailure" {
			t.Setenv("FAIL_BUILD", "1")
		}
		if name == "pushFailure" {
			t.Setenv("FAIL_PUSH", "1")
		}
		err = images.AppleBuild("registry/image", ".")
	}
	return err
}

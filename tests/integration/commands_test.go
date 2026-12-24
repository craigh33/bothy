//go:build integration

package integration

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/cluster"
	"github.com/craigh33/bothy/internal/images"
	"github.com/craigh33/bothy/internal/ministack"
	"github.com/craigh33/bothy/internal/stack"
	"github.com/craigh33/bothy/internal/workspace"
)

// Stand-ins for the command-line tools record the exact calls made by the
// cluster and builder code without ever contacting a local runtime.
func TestMain(m *testing.M) {
	tool := filepath.Base(os.Args[0])
	if os.Getenv("BOTHY_FIXTURE") != "" && (tool == "kubectl" || tool == "container" || tool == "aws") {
		args := strings.Join(os.Args[1:], " ")
		f, err := os.OpenFile(os.Getenv("BOTHY_FIXTURE"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
		if err != nil {
			os.Exit(20)
		}
		if _, err := fmt.Fprintln(f, tool, args); err != nil {
			os.Exit(20)
		}
		if err := f.Close(); err != nil {
			os.Exit(20)
		}
		switch {
		case tool == "aws":
			if os.Getenv("AWS_PROFILE") != "" || os.Getenv("AWS_CONFIG_FILE") != os.DevNull ||
				os.Getenv("AWS_ACCESS_KEY_ID") != "test" ||
				!strings.HasPrefix(args, "--endpoint-url http://127.0.0.1:12345 ") {
				os.Exit(19)
			}
			if !strings.Contains(args, "get-bucket-notification-configuration") {
				fmt.Println("{}")
			}
		case args == "config view -o json":
			fmt.Printf(`{"contexts":[{"name":"demo","context":{"cluster":"%s"}}]}`, os.Getenv("FAKE_CLUSTER"))
		case strings.Contains(args, "get namespace"):
			fmt.Print("another")
		case strings.Contains(args, "get nodes"):
			fmt.Println("node-a")
		case strings.Contains(args, "findmnt"):
			fmt.Println("rw,relatime")
		case strings.Contains(args, "test -f"):
			os.Exit(1)
		case strings.Contains(args, "cat /var/lib/kubelet"):
			fmt.Println("imageMaximumGCAge: 24h")
		case strings.HasPrefix(args, "build ") && os.Getenv("FAIL_BUILD") == "1":
			os.Exit(23)
		case strings.HasPrefix(args, "image push") && os.Getenv("FAIL_PUSH") == "1":
			os.Exit(31)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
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
	s := stack.Stack{
		Target: cluster.Target{Cluster: "demo", Context: "demo", Backend: "apple", Namespace: "bothy-app", Owner: "mine"},
	}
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
			var err error
			switch tc.name {
			case "forwardExit":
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
				if tc.name == "buildFailure" {
					t.Setenv("FAIL_BUILD", "1")
				}
				if tc.name == "pushFailure" {
					t.Setenv("FAIL_PUSH", "1")
				}
				err = images.AppleBuild("registry/image", ".")
			}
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

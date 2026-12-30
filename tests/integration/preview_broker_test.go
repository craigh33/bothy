//go:build integration

package integration

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/preview"
	mocks "github.com/craigh33/bothy/tests/mocks/preview"
)

// Only this test binary trusts the fixture directory and its owner.
func previewCLI(t *testing.T, socket string) string {
	t.Helper()
	source, err := filepath.Abs("../../internal/preview/broker/client.go")
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	for from, to := range map[string]string{
		`"/var/run/bothy/preview.sock"`: strconv.Quote(socket),
		"owner.Uid != 0":                "owner.Uid != " + strconv.Itoa(os.Getuid()),
	} {
		if bytes.Count(data, []byte(from)) != 1 {
			t.Fatal("cannot isolate the broker client")
		}
		data = bytes.Replace(data, []byte(from), []byte(to), 1)
	}
	dir := t.TempDir()
	copyPath := filepath.Join(dir, "client.go")
	if err = os.WriteFile(copyPath, data, 0600); err != nil {
		t.Fatal(err)
	}
	overlay := filepath.Join(dir, "overlay.json")
	data, err = json.Marshal(map[string]map[string]string{"Replace": {source: copyPath}})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(overlay, data, 0600); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "bothy")
	runKind(t, "../..", "go", "build", "-overlay", overlay, "-o", bin, "./cmd")
	return bin
}

func previewService(t *testing.T, routes *mocks.MockRoutes) *preview.Service {
	t.Helper()
	run := preview.Run{
		Project: "shop", PR: 42, Generation: 1, Revision: "abc", Owner: "ci", PolicyUID: "team",
		ExpiresAt: time.Now().UTC().Add(time.Hour),
		Attempt:   cluster.Attempt{ID: "ci", Claim: strings.Repeat("a", 32), NamespaceUID: "namespace"},
		ClusterID: "staging", Namespace: "shop", Service: "api", ServiceUID: "service", Port: 8080,
	}
	var live preview.Observation
	routes.LookupFunc = func(context.Context, preview.Gateway, string) (preview.Observation, error) {
		observed := live
		if live.Version.UID != "" {
			live.Ready = true
		}
		return observed, nil
	}
	routes.PutFunc = func(_ context.Context, r preview.Route, _ preview.Version) error {
		live = preview.Observation{Route: r, Version: preview.Version{UID: "route", ResourceVersion: "1"}}
		return nil
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	return &preview.Service{
		Directory: dir, Routes: routes,
		Gateway: preview.Gateway{Domain: "preview.example", Name: "private", UID: "gateway", Namespace: "platform",
			Listener: "https", Proxy: "auth", ProxyUID: "proxy", Port: 443},
		Platform: &mocks.MockPlatform{
			ResolveFunc: func(context.Context) (preview.Run, error) { return run, nil },
			VerifyFunc: func(context.Context, preview.Run, preview.Gateway) (preview.Protection, error) {
				return preview.Protection{Project: run.Project, PolicyUID: run.PolicyUID, PrivateListener: true,
					CurrentAttempt: true, TargetVerified: true, IndependentExpiry: true}, nil
			},
		},
	}
}

func TestPreviewBroker(t *testing.T) {
	// Leave room for the Unix socket name even under long CI temporary paths.
	dir, err := os.MkdirTemp("/tmp", "bothy-broker-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(dir)
	socket := filepath.Join(dir, "preview.sock")
	bin := previewCLI(t, socket)
	work, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(work, "bothy.yaml")
	if err = os.WriteFile(file, []byte("projects: {api: {image: nginx}}"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BOTHY_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("SHELL", "/bin/sh")
	t.Setenv("BOTHY_TEST_BINARY", bin)
	// Even before the socket appears, a pipe is never a confirmation source.
	cmd := exec.Command(bin, "preview", "api", "--share")
	cmd.Dir, cmd.Stdin = work, strings.NewReader("share api\n")
	if out, err := cmd.CombinedOutput(); err == nil || !bytes.Contains(out, []byte("interactive terminal")) {
		t.Fatalf("non-interactive sharing: %s, %v", out, err)
	}
	var routes mocks.MockRoutes
	stop := servePreviews(t, socket, file, &routes)
	defer stop()
	const link = "https://pr-42-shop.preview.example"
	data := runKind(t, work, bin, "preview", "api", "--share", "--json")
	if !strings.Contains(data, `"published":false`) || !strings.Contains(data, link) || len(routes.PutCalls()) != 0 {
		t.Fatal(data)
	}
	for _, want := range []string{"preview pending", "Published " + link} {
		out := publishPreview(t, work)
		if !strings.Contains(out, want) || !strings.Contains(out, "Shop members") || len(routes.PutCalls()) != 1 {
			t.Fatalf("expected %q and one route write, got %q and %d writes", want, out, len(routes.PutCalls()))
		}
	}
}

func servePreviews(t *testing.T, socket, file string, routes *mocks.MockRoutes) func() {
	t.Helper()
	service := previewService(t, routes)
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(socket, 0600); err != nil {
		listener.Close()
		t.Fatal(err)
	}
	broker := preview.Broker{Select: func(_ context.Context, path, project string) (*preview.Service, string, error) {
		if path != file || project != "api" {
			return nil, "", preview.ErrDenied
		}
		return service, "Shop members", nil
	}}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			if err = broker.Serve(t.Context(), conn); err != nil {
				t.Error(err)
			}
			conn.Close()
		}
	}()
	return func() {
		listener.Close()
		<-done
	}
}

func publishPreview(t *testing.T, dir string) string {
	t.Helper()
	const launch = `exec "$BOTHY_TEST_BINARY" preview api --share`
	args := []string{"-qfc", launch, os.DevNull}
	if runtime.GOOS == "darwin" {
		args = []string{"-q", os.DevNull, "/bin/sh", "-c", launch}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "script", args...)
	cmd.Dir = dir
	cmd.WaitDelay = time.Second
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cmd.ProcessState == nil {
			cancel()
			cmd.Wait()
		}
	}()
	var log bytes.Buffer
	terminal := dashboardTerminal{input: in, output: bufio.NewReader(io.TeeReader(out, &log))}
	terminal.wait(t, `Type "share api" to publish this temporary preview: `)
	terminal.press(t, "share api\r")
	if _, err = io.Copy(io.Discard, terminal.output); err != nil {
		t.Fatal(err)
	}
	if err = cmd.Wait(); err != nil && !strings.Contains(log.String(), "preview pending") {
		t.Fatalf("share preview: %v, %s", err, log.String())
	}
	return log.String()
}

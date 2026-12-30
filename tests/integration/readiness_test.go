//go:build integration

package integration

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/host/store"
	"github.com/craigh33/bothy/internal/workspace"
)

func TestWait(t *testing.T) {
	dir := t.TempDir()
	w := workspace.Workspace{Home: dir, File: filepath.Join(dir, "bothy.yaml")}
	if _, err := w.Open("", "", false); err != nil {
		t.Fatal(err)
	}
	w.State = workspace.State{
		Name: "shop", Path: w.File, Namespace: w.Namespace, Phase: "running", Runtime: "kind", Cluster: "bothy-private",
		Selected: []string{"api"}, CleanupPending: true,
	}
	if err := store.Save(w.StatePath, w.State); err != nil {
		t.Fatal(err)
	}
	const script = `#!/bin/sh
case "$*" in
  "--context kind-bothy-private -n bothy-$OWNER "*) ;;
  *) exit 1 ;;
esac
if [ ! -f "$READY" ]; then
  echo "sensitive stderr" >&2
  : > "$READY"
  exit 1
fi
echo '{"items":[{"kind":"Deployment","metadata":{"name":"api","labels":{"bothy.dev/workspace":"'"$OWNER"'"}},"spec":{"replicas":1},"status":{"readyReplicas":1}}]}'
`
	if err := os.WriteFile(filepath.Join(dir, "kubectl"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("READY", filepath.Join(dir, "ready"))
	t.Setenv("OWNER", w.Owner)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	got, err := app.Wait(ctx, w)
	if err != nil || !got.EndpointsReady || !got.WorkloadsReady || got.Outcome != "ready" {
		t.Fatal(got, err)
	}
	var lc net.ListenConfig
	occupied, err := lc.Listen(ctx, "tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = occupied.Close() }()
	addr, ok := occupied.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatal(occupied.Addr())
	}
	w.State.Ports = map[string]workspace.Binding{"api:80": {PID: os.Getpid(), Local: addr.Port}}
	if err = store.Save(w.StatePath, w.State); err != nil {
		t.Fatal(err)
	}
	short, stop := context.WithTimeout(ctx, 400*time.Millisecond)
	defer stop()
	got, err = app.Wait(short, w)
	if !errors.Is(err, context.DeadlineExceeded) || !got.WorkloadsReady || got.EndpointsReady ||
		!strings.Contains(got.Reason, "api:80") || strings.Contains(got.Reason, "sensitive") {
		t.Fatal(got, err)
	}
}

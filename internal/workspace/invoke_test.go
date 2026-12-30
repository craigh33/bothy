package workspace

import (
	"net"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/craigh33/bothy/internal/cloud/function"
	"github.com/craigh33/bothy/internal/deploy/compose"
	"github.com/craigh33/bothy/internal/project/checkout"
	"github.com/craigh33/bothy/tests/mocks"
)

func TestInvoke(t *testing.T) {
	t.Setenv("DOCKER_HOST", "")
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	port := srv.Listener.Addr().(*net.TCPAddr).Port
	w := Workspace{File: filepath.Join("../../examples/function", checkout.DefaultFile)}
	w.Namespace = "bothy-demo"
	w.State = State{
		Namespace: w.Namespace, Runtime: compose.Runtime, ClusterID: "engine", Cluster: "local",
		Phase: phaseRunning, Selected: []string{"api"},
		Ports: map[string]Binding{"api:80": {Service: "api", Local: port}},
		Compose: &compose.Instance{Project: w.Namespace, Owner: "ours", Containers: []string{"abc"},
			Functions: map[string]function.Target{"api": {Protocol: "http", Port: 80}}},
	}
	engine := composeRunner{w: &w, id: "engine", running: true}
	id, host, health := "abc", "127.0.0.1", "healthy"
	w.Commands = &mocks.MockRunner{OutputFunc: func(cmd *exec.Cmd) (string, error) {
		a := cmd.Args
		if len(a) > 4 && a[3] == "container" && a[4] == "ls" {
			return id, nil
		}
		out, err := engine.output(cmd)
		return strings.NewReplacer("48000", strconv.Itoa(port), "127.0.0.1", host, "healthy", health).Replace(out), err
	}}
	const fixture = "events/order.json"
	if _, err := w.Invoke(t.Context(), "api", fixture); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, service, phase, container, address, health string }{
		{"stopped", "api", Stopped, "abc", "127.0.0.1", "healthy"},
		{"disabled", "other", phaseRunning, "abc", "127.0.0.1", "healthy"},
		{"replaced", "api", phaseRunning, "other", "127.0.0.1", "healthy"},
		{"public", "api", phaseRunning, "abc", "0.0.0.0", "healthy"},
		{"starting", "api", phaseRunning, "abc", "127.0.0.1", "starting"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w.State.Phase, id, host, health = tc.phase, tc.container, tc.address, tc.health
			if _, err := w.Invoke(t.Context(), tc.service, fixture); err == nil {
				t.Fatal("accepted unsafe target")
			}
		})
	}
	if calls.Load() != 1 {
		t.Fatal("unexpected invocations", calls.Load())
	}
}

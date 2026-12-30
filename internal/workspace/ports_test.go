package workspace

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/host/store"
)

func TestAllocate(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := listener.Close(); err != nil {
			t.Error(err)
		}
	}()
	busy := listener.Addr().(*net.TCPAddr).Port
	w := Workspace{ports: map[string]Binding{}, reserved: map[int]bool{}}
	a, err := w.allocate("web", 80, busy)
	if err != nil {
		t.Fatal(err)
	}
	b, err := w.allocate("api", 80, busy)
	if err != nil {
		t.Fatal(err)
	}
	if a == busy || b == busy || a == b {
		t.Fatalf("collision %d %d %d", a, b, busy)
	}
	if _, err = w.allocate("web", 80, busy); err == nil {
		t.Fatal("duplicate port accepted")
	}
	var old State
	if err = json.Unmarshal(
		[]byte(fmt.Sprintf(`{"ports":{"web:80":{"requested":%d,"local":%d}}}`, busy, a)),
		&old,
	); err != nil {
		t.Fatal(err)
	}
	w = Workspace{State: old, ports: map[string]Binding{}, reserved: map[int]bool{}}
	if port, err := w.allocate("web", 80, busy); err != nil || port != a {
		t.Fatal(port, err)
	}
}

func TestReservePorts(t *testing.T) {
	w := Workspace{Home: t.TempDir(), reserved: map[int]bool{}, ports: map[string]Binding{}}
	dir := filepath.Join(w.Home, "stacks", "aaaaaaaaaaaa")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "state.json")
	if err := os.WriteFile(file, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := w.reservePorts(); err != nil {
		t.Fatalf("launch without forwards was blocked: %v", err)
	}
	if _, err := w.allocate("api", 80, 8080); err == nil || !strings.Contains(err.Error(), "reservations") {
		t.Fatalf("unchecked port allocation: %v", err)
	}
	state := State{
		Namespace: "bothy-aaaaaaaaaaaa",
		Phase:     phaseRunning,
		Ports:     map[string]Binding{"web:80": {Local: 8080}},
	}
	if err := store.Save(file, state); err != nil {
		t.Fatal(err)
	}
	if err := w.reservePorts(); err != nil {
		t.Fatal(err)
	}
	if port, err := w.allocate("api", 80, 8080); err != nil || port == 8080 {
		t.Fatalf("port after state recovery: %d, %v", port, err)
	}
}

func TestStartForwardApproval(t *testing.T) {
	denied := errors.New("approval revoked")
	w := Workspace{DataDir: t.TempDir(), Approval: func() error { return denied }}
	t.Setenv("PATH", t.TempDir())
	if _, _, err := w.startForward(t.Context(), "web:80", Binding{Local: 8080}); !errors.Is(err, denied) {
		t.Fatal("forward started or wrote a log before review", err)
	}
	if entries, err := os.ReadDir(w.DataDir); err != nil || len(entries) > 0 {
		t.Fatal(entries, err)
	}
}

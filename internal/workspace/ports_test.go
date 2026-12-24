package workspace

import (
	"encoding/json"
	"fmt"
	"net"
	"testing"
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

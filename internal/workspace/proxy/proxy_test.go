package proxy

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/craigh33/bothy/internal/host/store"
	"github.com/craigh33/bothy/internal/workspace"
)

func TestRoutes(t *testing.T) {
	first := workspace.State{
		Name:      "shop",
		Namespace: "bothy-aaaaaaaaaaaa",
		Phase:     "running",
		HTTP:      map[string]int{"api": 8080},
	}
	second := first
	second.Namespace = "bothy-bbbbbbbbbbbb"
	second.Phase = "watching"
	hosts := routes(workspace.Inventory{States: []workspace.State{first, second}})
	if len(hosts) != 2 || hosts["api.shop.aaaaaaaaaaaa.localhost"].stack.Namespace != first.Namespace ||
		hosts["api.shop.bbbbbbbbbbbb.localhost"].stack.Namespace != second.Namespace {
		t.Fatal(hosts)
	}
	second.Environment = "preview"
	hosts = routes(workspace.Inventory{States: []workspace.State{first, second}})
	if len(hosts) != 4 || hosts["api.shop.localhost"].stack.Namespace != first.Namespace ||
		hosts["api.shop.preview.localhost"].stack.Namespace != second.Namespace {
		t.Fatal(hosts)
	}
	third := second
	third.Namespace = "bothy-cccccccccccc"
	hosts = routes(workspace.Inventory{States: []workspace.State{first, second, third}})
	if _, exists := hosts["api.shop.preview.localhost"]; exists ||
		hosts["api.shop.localhost"].stack.Namespace != first.Namespace {
		t.Fatal(hosts)
	}
	second.Phase = "stopped"
	hosts = routes(workspace.Inventory{States: []workspace.State{first, second}})
	if len(hosts) != 2 || hosts["api.shop.localhost"].stack.Namespace != first.Namespace {
		t.Fatal(hosts)
	}
	first.HTTP = nil
	if hosts := routes(workspace.Inventory{States: []workspace.State{first, second}}); len(hosts) > 0 {
		t.Fatal(hosts)
	}
}

func TestHandler(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, "stacks", "aaaaaaaaaaaa")
	bad := filepath.Join(home, "stacks", "bbbbbbbbbbbb")
	for _, path := range []string{dir, bad} {
		if err := os.MkdirAll(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	s := workspace.State{
		Name: "shop", Namespace: "bothy-aaaaaaaaaaaa", Phase: "running", HTTP: map[string]int{"api": 8080},
	}
	if err := store.Save(filepath.Join(dir, "state.json"), s); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(bad, "state.json")
	if err := os.WriteFile(file, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	h := handler(home, 8888)
	for _, tc := range []struct {
		host   string
		status int
		repair bool
	}{
		{"api.shop.localhost", http.StatusNotFound, false},
		{"api.shop.aaaaaaaaaaaa.localhost", http.StatusBadGateway, false},
		{"api.shop.localhost", http.StatusBadGateway, true},
	} {
		if tc.repair {
			if err := store.Save(file, workspace.State{Namespace: "bothy-bbbbbbbbbbbb", Phase: "stopped"}); err != nil {
				t.Fatal(err)
			}
		}
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
		req.Host = tc.host
		response := httptest.NewRecorder()
		h.ServeHTTP(response, req)
		if response.Code != tc.status {
			t.Fatalf("%s: %d, %s", tc.host, response.Code, response.Body)
		}
	}
}

func TestRun(t *testing.T) {
	var network net.ListenConfig
	reserved, err := network.Listen(t.Context(), "tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr, ok := reserved.Addr().(*net.TCPAddr)
	if err = reserved.Close(); err != nil || !ok {
		t.Fatal(err, addr)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var ready Info
	err = Run(ctx, t.TempDir(), addr.Port, func(info Info) {
		ready = info
		cancel()
	})
	if err != nil || ready.Address != addr.String() || ready.Unreadable != nil {
		t.Fatal(err, ready)
	}
	next, err := network.Listen(t.Context(), "tcp4", addr.String())
	if err != nil {
		t.Fatal("proxy still listening after cancellation", err)
	}
	if err = next.Close(); err != nil {
		t.Fatal(err)
	}
}

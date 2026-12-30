//go:build integration

package integration

import (
	"context"
	"net"
	"net/http"
	"os"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/craigh33/bothy/internal/workspace/proxy"
)

// Bind a fresh proxy each time, as when restarting it during a dev session.
func (k kindSuite) checkPrivateURL(t *testing.T, host string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	var network net.ListenConfig
	listener, err := network.Listen(ctx, "tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address, ok := listener.Addr().(*net.TCPAddr)
	if err = listener.Close(); err != nil || !ok {
		t.Fatal(address, err)
	}
	ready := make(chan proxy.Info, 1)
	done := make(chan error, 1)
	go func() {
		done <- proxy.Run(ctx, os.Getenv("BOTHY_HOME"), address.Port, func(info proxy.Info) { ready <- info })
	}()
	select {
	case err = <-done:
		t.Fatalf("proxy startup: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	case info := <-ready:
		want := "http://" + net.JoinHostPort(host, strconv.Itoa(address.Port))
		if !slices.Contains(info.URLs, want) {
			t.Fatalf("missing %s in %v", want, info.URLs)
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+address.String()+"/", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = host
	resp, err := k.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatal(host, resp.Status)
	}
	cancel()
	if err = <-done; err != nil {
		t.Fatal(err)
	}
}

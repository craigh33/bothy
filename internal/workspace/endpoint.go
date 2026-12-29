package workspace

import (
	"context"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Reachable checks the saved listener without following redirects or consulting an HTTP proxy.
func (w *Workspace) Reachable(ctx context.Context, key string) bool {
	b := w.State.Ports[key]
	if b.Local < 1 || b.Local > 65535 || b.PID <= 0 {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(b.Local))
	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "tcp4", addr)
	if err != nil {
		return false
	}
	defer func() { _ = conn.Close() }()
	if !w.OwnsContext(ctx, key, b) {
		return false
	}
	name, port, _ := strings.Cut(key, ":")
	if w.State.HTTP[name] == 0 || strconv.Itoa(w.State.HTTP[name]) != port {
		return true
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, "http://"+addr+"/", nil)
	if err != nil {
		return false
	}
	transport := http.Transport{
		DisableKeepAlives: true,
		DialContext:       func(context.Context, string, string) (net.Conn, error) { return conn, nil },
	}
	resp, err := transport.RoundTrip(req)
	if err != nil {
		return false
	}
	_ = resp.Body.Close()
	return resp.StatusCode < http.StatusInternalServerError
}

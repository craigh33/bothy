package workspace

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/craigh33/bothy/internal/project/config"
)

// ProxyHost gives each checkout a stable name independent of its current loopback port.
func (s State) ProxyHost(service string) string {
	if s.HTTP[service] == 0 || s.Name == "" || s.Namespace == "" {
		return ""
	}
	return service + "." + s.Name + "." + strings.TrimPrefix(s.Namespace, "bothy-") + ".localhost"
}

// Reachable checks the saved listener without following redirects or consulting an HTTP proxy.
func (w *Workspace) Reachable(ctx context.Context, key string) bool {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	name, port, _ := strings.Cut(key, ":")
	if w.State.HTTP[name] == 0 || strconv.Itoa(w.State.HTTP[name]) != port {
		conn, _ := w.dialForward(ctx, key)
		if conn == nil {
			return false
		}
		_ = conn.Close()
		return true
	}
	resp := w.probeHTTP(ctx, key, "/")
	if resp == nil {
		return false
	}
	_ = resp.Body.Close()
	return resp.StatusCode < http.StatusInternalServerError
}

func (w *Workspace) dialForward(ctx context.Context, key string) (net.Conn, string) {
	b := w.State.Ports[key]
	if b.Local < 1 || b.Local > 65535 || b.PID <= 0 && w.State.Compose == nil {
		return nil, ""
	}
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(b.Local))
	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "tcp4", addr)
	if err != nil {
		return nil, ""
	}
	if w.State.Compose == nil && !w.OwnsContext(ctx, key, b) {
		_ = conn.Close()
		return nil, ""
	}
	return conn, addr
}

func (w *Workspace) probeHTTP(ctx context.Context, key, path string) *http.Response {
	conn, addr := w.dialForward(ctx, key)
	if conn == nil {
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, "http://"+addr+path, nil)
	if err != nil || req.URL.Host != addr {
		_ = conn.Close()
		return nil
	}
	transport := http.Transport{
		DisableKeepAlives: true,
		DialContext:       func(context.Context, string, string) (net.Conn, error) { return conn, nil },
	}
	resp, err := transport.RoundTrip(req)
	if err != nil {
		_ = conn.Close()
		return nil
	}
	return resp
}

func (w *Workspace) httpPorts(c config.Config) map[string]int {
	ports := map[string]int{}
	web := config.WebPorts()
	for _, name := range slices.Concat(w.Plan.Addons, w.Plan.Presets) {
		if port := web[name]; port > 0 && c.Addons[name].Overlay == "" && c.Addons[name].File == "" {
			if _, ok := w.ports[fmt.Sprintf("%s:%d", name, port)]; ok {
				ports[name] = port
			}
		}
	}
	for name, p := range c.Projects {
		if *p.Deploy && p.HTTPPort != 0 {
			ports[name] = p.HTTPPort
		}
	}
	return ports
}

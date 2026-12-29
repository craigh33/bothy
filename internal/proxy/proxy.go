// Package proxy routes local HTTP requests to verified workspace port forwards.
package proxy

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/craigh33/bothy/internal/workspace"
)

type route struct {
	stack   workspace.State
	service string
}

// Keep a worktree-specific address even when a second checkout shares the name.
func routes(list workspace.Inventory) map[string]route {
	result := map[string]route{}
	counts := map[string]int{}
	for _, st := range list.States {
		if st.Phase == "running" || st.Phase == "watching" || st.Phase == "starting" {
			counts[st.String()]++
		}
	}
	for _, st := range list.States {
		if st.Phase != "running" && st.Phase != "watching" {
			continue
		}
		for name := range st.HTTP {
			dest := route{st, name}
			result[name+"."+st.Name+"."+strings.TrimPrefix(st.Namespace, "bothy-")+".localhost"] = dest
			if list.Unreadable == nil && counts[st.String()] == 1 {
				alias := st.Name
				if st.Environment != "" {
					alias += "." + st.Environment
				}
				result[name+"."+alias+".localhost"] = dest
			}
		}
	}
	return result
}

// Info describes the bound loopback listener and its initial workspace routes.
type Info struct {
	Address    string
	URLs       []string
	Unreadable error
}

// Serve routes localhost requests to the current workspace port forwards.
func Serve(home string, port int) error {
	return Run(context.Background(), home, port, func(info Info) {
		if info.Unreadable != nil {
			fmt.Fprintln(os.Stderr, "bothy: use workspace ID addresses until all files are readable:", info.Unreadable)
		}
		fmt.Fprintf(os.Stdout, "Bothy HTTP proxy on %s. Press Ctrl-C to stop.\n", info.Address)
		for _, u := range info.URLs {
			fmt.Fprintln(os.Stdout, u)
		}
	})
}

// Run reports a successful bind and closes the listener when ctx is cancelled.
func Run(ctx context.Context, home string, port int, ready func(Info)) error {
	if port < 1 || port > 65535 {
		return errors.New("port must be between 1 and 65535")
	}
	list, err := workspace.List(home)
	if err != nil {
		return err
	}
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	bind, cancel := context.WithTimeout(ctx, 5*time.Second)
	var network net.ListenConfig
	listener, err := network.Listen(bind, "tcp4", addr)
	cancel()
	if err != nil {
		return err
	}
	defer func() { _ = listener.Close() }()
	info := Info{Address: addr, Unreadable: list.Unreadable}
	for name, dest := range routes(list) {
		if _, _, ok := dest.forwardURL(ctx, port); !ok {
			continue
		}
		info.URLs = append(info.URLs, "http://"+net.JoinHostPort(name, strconv.Itoa(port)))
	}
	slices.Sort(info.URLs)
	if ready != nil {
		ready(info)
	}
	srv := http.Server{
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       time.Minute,
		Handler:           handler(home, port),
	}
	stop := context.AfterFunc(ctx, func() { _ = srv.Close() })
	defer stop()
	if err = srv.Serve(listener); ctx.Err() != nil && errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

func handler(home string, port int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodConnect || r.URL.IsAbs() {
			http.Error(w, "Expected a local HTTP request", http.StatusBadRequest)
			return
		}
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil {
			host = r.Host
		}
		list, err := workspace.List(home)
		if err != nil {
			http.Error(w, "Workspace state unavailable", http.StatusServiceUnavailable)
			return
		}
		dest, ok := routes(list)[strings.ToLower(host)]
		if !ok {
			http.NotFound(w, r)
			return
		}
		target, transport, ok := dest.forwardURL(r.Context(), port)
		if !ok {
			http.Error(w, "Forward offline. Check bothy wait.", http.StatusBadGateway)
			return
		}
		proxy := httputil.ReverseProxy{Transport: transport, Rewrite: func(req *httputil.ProxyRequest) {
			req.SetURL(target)
			req.Out.Host = req.In.Host
			req.SetXForwarded()
		}}
		proxy.ServeHTTP(w, r)
	}
}

func (dest route) forwardURL(ctx context.Context, port int) (*url.URL, *http.Transport, bool) {
	st := dest.stack
	key := fmt.Sprintf("%s:%d", dest.service, st.HTTP[dest.service])
	forward := st.Ports[key]
	var ws workspace.Workspace
	ws.Namespace = st.Namespace
	ws.Context = st.Cluster
	if st.Runtime == "kind" {
		ws.Context = "kind-" + st.Cluster
	}
	if forward.Local < 1 || forward.Local > 65535 || forward.Local == port || !ws.OwnsContext(ctx, key, forward) {
		return nil, nil, false
	}
	addr := fmt.Sprintf("127.0.0.1:%d", forward.Local)
	transport := &http.Transport{
		DisableKeepAlives: true,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var dialer net.Dialer
			conn, err := dialer.DialContext(ctx, "tcp4", addr)
			if err != nil {
				return nil, err
			}
			// A different process may have reclaimed the port since the state was read.
			if !ws.OwnsContext(ctx, key, forward) {
				_ = conn.Close()
				return nil, errors.New("forward changed")
			}
			return conn, nil
		},
	}
	return &url.URL{Scheme: "http", Host: addr}, transport, true
}

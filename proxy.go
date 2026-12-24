package main

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"slices"
	"strings"
	"time"
)

type route struct {
	stack   state
	service string
}

// Keep a worktree-specific address even when a second checkout shares the name.
func routes(states []state) map[string]route {
	result := map[string]route{}
	counts := map[string]int{}
	for _, st := range states {
		if st.Phase == "running" {
			counts[st.String()]++
		}
	}
	for _, st := range states {
		if st.Phase != "running" {
			continue
		}
		for name := range st.HTTP {
			dest := route{st, name}
			result[name+"."+st.Name+"."+strings.TrimPrefix(st.Namespace, "bothy-")+".localhost"] = dest
			if counts[st.String()] == 1 {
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

func serveProxy(home string, port int) error {
	if port < 1 || port > 65535 {
		return errors.New("port must be between 1 and 65535")
	}
	states, err := workspaces(home)
	if err != nil {
		return err
	}
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	listener, err := net.Listen("tcp4", addr)
	if err != nil {
		return err
	}
	defer listener.Close()
	fmt.Printf("Bothy HTTP proxy on %s. Press Ctrl-C to stop.\n", addr)
	var hosts []string
	for name := range routes(states) {
		hosts = append(hosts, name)
	}
	slices.Sort(hosts)
	for _, h := range hosts {
		fmt.Printf("http://%s:%d\n", h, port)
	}
	srv := http.Server{ReadHeaderTimeout: 5 * time.Second, IdleTimeout: time.Minute, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodConnect || r.URL.IsAbs() {
			http.Error(w, "Expected a local HTTP request", http.StatusBadRequest)
			return
		}
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil {
			host = r.Host
		}
		states, err := workspaces(home)
		if err != nil {
			http.Error(w, "Workspace state unavailable", http.StatusServiceUnavailable)
			return
		}
		dest, ok := routes(states)[strings.ToLower(host)]
		if !ok {
			http.NotFound(w, r)
			return
		}
		st := dest.stack
		key := fmt.Sprintf("%s:%d", dest.service, st.HTTP[dest.service])
		forward := st.Ports[key]
		var ws workspace
		ws.Namespace = st.Namespace
		ws.Context = st.Cluster
		if st.Runtime == "kind" {
			ws.Context = "kind-" + st.Cluster
		}
		if forward.Local < 1 || forward.Local > 65535 || forward.Local == port || !ws.owns(key, forward) {
			http.Error(w, "Forward offline. Run bothy ports --repair.", http.StatusBadGateway)
			return
		}
		target := url.URL{Scheme: "http", Host: fmt.Sprintf("127.0.0.1:%d", forward.Local)}
		proxy := httputil.ReverseProxy{Rewrite: func(req *httputil.ProxyRequest) {
			req.SetURL(&target)
			req.Out.Host = req.In.Host
			req.SetXForwarded()
		}}
		proxy.ServeHTTP(w, r)
	})}
	return srv.Serve(listener)
}

// Command linked demonstrates an application checking its own dependency.
package main

import (
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"time"
)

type payments struct {
	client  *http.Client
	address string
	token   string
}

func main() {
	client := &http.Client{
		Timeout:       3 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	mux.Handle("HEAD /health/payments", payments{client, os.Getenv("PAYMENTS_URL"), os.Getenv("PAYMENTS_TOKEN")})
	server := http.Server{Addr: ":8080", Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	log.Fatal(server.ListenAndServe())
}

func (p payments) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	req, err := http.NewRequestWithContext(r.Context(), http.MethodHead, p.address, nil)
	if err != nil || req.URL.Scheme != "https" || req.URL.Host == "" || req.URL.User != nil || p.token == "" {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	req.Header.Set("Authorization", "Bearer "+p.token)
	resp, err := p.client.Do(req)
	if err != nil {
		var dns *net.DNSError
		if errors.As(err, &dns) {
			w.Header().Set("Bothy-Connection", "dns")
		}
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	_ = resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK, http.StatusNoContent:
		w.WriteHeader(http.StatusNoContent)
	case http.StatusUnauthorized, http.StatusForbidden:
		w.WriteHeader(http.StatusForbidden)
	default:
		w.WriteHeader(http.StatusBadGateway)
	}
}

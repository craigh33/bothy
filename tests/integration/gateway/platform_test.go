//go:build integration

package gateway_test

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/preview"
)

const (
	domain    = "preview.test"
	routeName = "pr-42-shop"
	address   = "https://" + routeName + "." + domain
	identity  = "/var/run/secrets/kubernetes.io/serviceaccount/"
	policy    = "shop-members"
)

type serviceAccount struct {
	transport *http.Transport
}

func (s serviceAccount) RoundTrip(req *http.Request) (*http.Response, error) {
	token, err := os.ReadFile(identity + "token")
	if err != nil {
		return nil, err
	}
	out := req.Clone(req.Context())
	out.Header.Set("Authorization", "Bearer "+string(token))
	return s.transport.RoundTrip(out)
}

func tlsConfig(t *testing.T, file string) *tls.Config {
	t.Helper()
	cert, err := os.ReadFile(file)
	roots := x509.NewCertPool()
	if err != nil || !roots.AppendCertsFromPEM(cert) {
		t.Fatal("missing fixture CA", err)
	}
	return &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots}
}

func target(t *testing.T, key string) string {
	t.Helper()
	data, err := os.ReadFile("/targets/" + key)
	if err != nil || len(data) == 0 {
		t.Fatal("missing fixture target", key, err)
	}
	return string(data)
}

func attempt(t *testing.T, file, id string, generation uint64) preview.Run {
	t.Helper()
	var meta struct {
		Namespace    string `json:"namespace"`
		NamespaceUID string `json:"namespaceUID"`
		Claim        string `json:"claim"`
		Service      string `json:"service"`
		ServiceUID   string `json:"serviceUID"`
		Port         uint16 `json:"port"`
	}
	if err := json.Unmarshal([]byte(target(t, file)), &meta); err != nil {
		t.Fatal(err)
	}
	return preview.Run{
		Project: "shop", PR: 42, Revision: id, Generation: generation, Owner: "shop-ci", PolicyUID: policy,
		Attempt:   cluster.Attempt{ID: id, Claim: meta.Claim, NamespaceUID: meta.NamespaceUID},
		ClusterID: target(t, "cluster"), Namespace: meta.Namespace, Service: meta.Service,
		ServiceUID: meta.ServiceUID, Port: meta.Port,
	}
}

type jobKey struct{}
type visitorKey struct{}

// The trusted test harness supplies both run identities directly from Kind.
// No checkout value or forwarded identity header participates in a decision.
type platform struct {
	service          preview.Service
	member, outsider string
	current          atomic.Pointer[preview.Run]
	revoked          atomic.Bool
}

func (*platform) Resolve(ctx context.Context) (preview.Run, error) {
	r, ok := ctx.Value(jobKey{}).(preview.Run)
	if !ok {
		return preview.Run{}, preview.ErrDenied
	}
	return r, nil
}

func (p *platform) Verify(_ context.Context, run preview.Run, gateway preview.Gateway) (preview.Protection, error) {
	current := p.current.Load()
	if current == nil || *current != run || gateway != p.service.Gateway {
		return preview.Protection{}, preview.ErrDenied
	}
	return preview.Protection{
		Project:           "shop",
		PolicyUID:         policy,
		CurrentAttempt:    true,
		PrivateListener:   true,
		IndependentExpiry: true,
		TargetVerified:    true,
	}, nil
}

func (p *platform) Membership(ctx context.Context, project string) (preview.Membership, error) {
	m := preview.Membership{Project: project, PolicyUID: policy}
	switch ctx.Value(visitorKey{}) {
	case p.member:
		m.Subject, m.Member = "member", !p.revoked.Load()
	case p.outsider:
		m.Subject = "outsider"
	}
	return m, nil
}

func (p *platform) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ctx := context.WithValue(r.Context(), visitorKey{}, r.Header.Get("Authorization"))
	run, err := p.service.Authorize(ctx, r.Host)
	if err != nil {
		http.Error(w, "denied", http.StatusForbidden)
		return
	}
	ctx, cancel := context.WithDeadline(ctx, run.ExpiresAt)
	defer cancel()
	host := net.JoinHostPort(run.Service+"."+run.Namespace+".svc", strconv.Itoa(int(run.Port)))
	proxy := httputil.ReverseProxy{Rewrite: func(req *httputil.ProxyRequest) {
		req.Out.Header = http.Header{"Content-Type": {"application/json"}}
		req.SetURL(&url.URL{Scheme: "http", Host: host})
	}}
	proxy.ServeHTTP(w, r.WithContext(ctx))
}

func startPlatform(t *testing.T) (*platform, *http.Client) {
	t.Helper()
	controllers := map[string]string{
		"istio": "istio.io/gateway-controller",
		"nginx": "gateway.nginx.org/nginx-gateway-controller",
	}
	directory := t.TempDir()
	if err := os.Chmod(directory, 0700); err != nil {
		t.Fatal(err)
	}
	p := &platform{member: "Bearer " + rand.Text(), outsider: "Bearer " + rand.Text()}
	p.service = preview.Service{
		Directory: directory, Platform: p,
		Gateway: preview.Gateway{
			Name: "shop", Namespace: "preview", UID: target(t, "gateway"),
			Listener: "private", Domain: domain, Proxy: "authorise", ProxyUID: target(t, "proxy"), Port: 8080,
		},
		Routes: preview.Kubernetes{
			Server: "https://kubernetes.default.svc", Controller: controllers[target(t, "class")],
			Transport: serviceAccount{transport: &http.Transport{TLSClientConfig: tlsConfig(t, identity+"ca.crt")}},
		},
	}
	listener, err := net.Listen("tcp", fmt.Sprintf(":%d", p.service.Gateway.Port))
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: p, ReadHeaderTimeout: 5 * time.Second}
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	t.Cleanup(func() {
		_ = server.Close()
		if err := <-done; !errors.Is(err, http.ErrServerClosed) {
			t.Error(err)
		}
	})
	gateway := net.JoinHostPort(target(t, "address"), "443")
	client := &http.Client{
		Timeout:       10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{
			TLSClientConfig: tlsConfig(t, "/trust/tls.crt"),
			DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
				var dialer net.Dialer
				return dialer.DialContext(ctx, network, gateway)
			},
		},
	}
	t.Cleanup(client.CloseIdleConnections)
	return p, client
}

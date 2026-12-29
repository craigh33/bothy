//go:build integration

package integration

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/craigh33/bothy/internal/workspace"
)

func (k kindSuite) paymentsEndpoint(t *testing.T) {
	home := os.Getenv("BOTHY_HOME")
	if home == "" || os.Getenv("CLUSTER_NAME") != "bothy-local" || os.Getenv("RUNNER_TEMP") == "" {
		t.Fatal("requires the disposable Kind runner")
	}
	t.Setenv("KUBECONFIG", filepath.Join(home, "clusters", "kind-bothy-local.kubeconfig"))
	target := runKind(t, k.root, "kubectl", "config", "current-context")
	if strings.TrimSpace(target) != "kind-bothy-local" {
		t.Fatal("expected the private Kind context")
	}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = os.CopyFS(dir, os.DirFS(filepath.Join(k.root, "examples/linked"))); err != nil {
		t.Fatal(err)
	}
	// The absolute in-cluster name keeps even the missing-service lookup inside Kind.
	const override = `external:
  payments: {context: kind-bothy-local, namespace: shop-team}
connections:
  billing:
    endpoint: {url: https://payments.shop-team.svc.cluster.local./health}
projects:
  api:
    env: {SSL_CERT_FILE: /billing/ca.crt}
    container:
      volumeMounts: [{name: trust, mountPath: /billing, readOnly: true}]
    pod:
      volumes:
        - name: trust
          secret: {secretName: payments-client, items: [{key: ca.crt, path: ca.crt}]}
`
	if err = os.WriteFile(filepath.Join(dir, "bothy.local.yaml"), []byte(override), 0600); err != nil {
		t.Fatal(err)
	}
	id := workspace.ID(filepath.Join(dir, "bothy.yaml"), "")
	ns := "bothy-" + id
	runKind(t, dir, "kubectl", "create", "namespace", ns)
	runKind(t, dir, "kubectl", "label", "namespace", ns, "bothy.dev/workspace="+id)
	runKind(t, dir, "kubectl", "create", "namespace", "shop-team")
	marker := rand.Text()
	paymentSecrets(t, ns, marker)
	file := filepath.Join(k.root, "tests/integration/testdata/payments.yaml")
	runKind(t, dir, "kubectl", "-n", "shop-team", "apply", "-f", file)
	runKind(t, dir, "kubectl", "-n", "shop-team", "rollout", "status", "deployment/payments", "--timeout=90s")
	t.Cleanup(func() { runKind(t, dir, k.binary, "down") })
	runKind(t, dir, k.binary, "up", "--runtime", "kind")
	runKind(t, dir, k.binary, "wait", "--timeout", "90s", "--json")
	const request = "HEAD /health HTTP/"
	if strings.Contains(runKind(t, dir, "kubectl", "-n", "shop-team", "logs", "deployment/payments"), request) {
		t.Fatal("startup contacted Payments without an explicit check")
	}
	k.expectCheck(t, dir, "billing", "ready", marker)
	if !strings.Contains(runKind(t, dir, "kubectl", "-n", "shop-team", "logs", "deployment/payments"), request) {
		t.Fatal("missing health request from the running application")
	}
	k.expectCheck(t, dir, "unknown", "unverified", marker)
	runKind(t, dir, "kubectl", "-n", "shop-team", "exec", "deployment/payments", "--", "touch", "/tmp/deny")
	k.expectCheck(t, dir, "billing", "denied", marker)
	runKind(t, dir, "kubectl", "-n", "shop-team", "delete", "service/payments")
	k.expectCheck(t, dir, "billing", "dns", marker)
}

func paymentSecrets(t *testing.T, ns, marker string) {
	t.Helper()
	dir := t.TempDir()
	runKind(t, dir, "openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes", "-days", "1",
		"-subj", "/CN=payments", "-addext", "subjectAltName=DNS:payments.shop-team.svc.cluster.local",
		"-keyout", "tls.key", "-out", "ca.crt")
	const server = `server {
  listen 443 ssl;
  keepalive_timeout 0;
  access_log /dev/stdout;
  ssl_certificate /etc/nginx/conf.d/ca.crt;
  ssl_certificate_key /etc/nginx/conf.d/tls.key;
  location = /health {
    if ($request_method != HEAD) { return 405; }
    if ($http_authorization != "Bearer %s") { return 403; }
    if (-f /tmp/deny) { return 403; }
    return 204;
  }
}`
	for file, content := range map[string]string{"default.conf": fmt.Sprintf(server, marker), "token": marker} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	runKind(t, dir, "kubectl", "-n", "shop-team", "create", "secret", "generic", "payments-server",
		"--from-file=ca.crt", "--from-file=tls.key", "--from-file=default.conf")
	runKind(t, dir, "kubectl", "-n", ns, "create", "secret", "generic", "payments-client",
		"--from-file=ca.crt", "--from-file=token")
}

func (k kindSuite) expectCheck(t *testing.T, dir, alias, status, marker string) {
	t.Helper()
	want := map[string]string{"application": "api", "connection": alias, "status": status}
	// Endpoint publication and the CoreDNS cache can outlive a Service change.
	deadline := time.Now().Add(45 * time.Second)
	for {
		var stderr bytes.Buffer
		cmd := exec.CommandContext(t.Context(), k.binary, "check", "api", alias, "--json")
		cmd.Dir, cmd.Stderr = dir, &stderr
		out, err := cmd.Output()
		for _, private := range []string{marker, "payments.shop-team.svc"} {
			if strings.Contains(stderr.String(), private) || strings.Contains(string(out), private) {
				t.Fatal("check disclosed private connection data")
			}
		}
		var result map[string]string
		if json.Unmarshal(out, &result) != nil || (err == nil) != (result["status"] == "ready") {
			t.Fatalf("invalid check output or exit code for %s: %v", alias, err)
		}
		if maps.Equal(result, want) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("expected %s for %s, got %s", status, alias, result["status"])
		}
		time.Sleep(time.Second)
	}
}

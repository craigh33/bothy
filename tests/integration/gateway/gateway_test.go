//go:build integration

package gateway_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/craigh33/bothy/internal/preview"
)

func publish(t *testing.T, p *platform, run preview.Run) {
	t.Helper()
	p.current.Store(&run)
	ctx, cancel := context.WithTimeout(context.WithValue(t.Context(), jobKey{}, run), time.Minute)
	defer cancel()
	for {
		link, err := p.service.Publish(ctx)
		if errors.Is(err, preview.ErrPending) && ctx.Err() == nil {
			time.Sleep(time.Second)
			continue
		}
		if err != nil || link != address {
			t.Fatalf("publish %s: %q, %v", run.Revision, link, err)
		}
		return
	}
}

func orders(t *testing.T, client *http.Client, visitor, item string, want int) []byte {
	t.Helper()
	method, payload := http.MethodGet, ""
	if item != "" {
		method, payload = http.MethodPost, `{"id":"1","item":"`+item+`"}`
	}
	deadline := time.Now().Add(40 * time.Second)
	warmup := method == http.MethodGet && want == http.StatusOK
	req, err := http.NewRequestWithContext(t.Context(), method, address+"/orders", strings.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	if visitor != "" {
		req.Header.Set("Authorization", visitor)
	}
	req.Header.Set("X-Forwarded-User", "member")
	req.Header.Set("Content-Type", "application/json")
	for {
		resp, err := client.Do(req.Clone(t.Context()))
		if err != nil && warmup && time.Now().Before(deadline) {
			time.Sleep(time.Second)
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
		if err != nil || resp.TLS == nil || len(resp.TLS.VerifiedChains) == 0 {
			t.Fatal("unverified HTTPS response", err)
		}
		if resp.StatusCode == want {
			return body
		}
		if !warmup || resp.StatusCode == http.StatusForbidden || time.Now().After(deadline) {
			t.Fatalf("%s /orders returned %d, want %d", method, resp.StatusCode, want)
		}
		time.Sleep(time.Second)
	}
}

func checkOrder(t *testing.T, client *http.Client, member, item string) {
	t.Helper()
	for range 15 {
		data := orders(t, client, member, "", http.StatusOK)
		var rows []struct {
			Item      string `json:"item"`
			Processed bool   `json:"processed"`
		}
		if err := json.Unmarshal(data, &rows); err != nil || len(rows) != 1 || rows[0].Item != item {
			t.Fatal("unexpected shop revision", err)
		}
		if rows[0].Processed {
			return
		}
		time.Sleep(time.Second)
	}
	t.Fatal("shop worker did not process the order")
}

// TestRunner is the second CI caller. Its private output pipe binds the
// publication request to the process launched by the trusted test harness.
func TestRunner(t *testing.T) {
	if os.Getenv("BOTHY_GATEWAY_JOB") != "b" {
		t.Skip("only invoked by TestGateway")
	}
	if _, err := os.Stdout.WriteString("publish"); err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, os.Stdin)
}

func startRunner(t *testing.T) *exec.Cmd {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "/qualify", "-test.run=^TestRunner$")
	cmd.Env = []string{"BOTHY_GATEWAY_JOB=b"}
	w, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	r, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cmd.ProcessState == nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	})
	var request [7]byte
	if _, err = io.ReadFull(r, request[:]); err != nil || string(request[:]) != "publish" {
		t.Fatal("runner did not request publication", err)
	}
	return cmd
}

func TestGateway(t *testing.T) {
	if os.Getenv("BOTHY_QUALIFY_GATEWAY") != "1" {
		t.Skip("requires the disposable gateway qualification pod")
	}
	p, client := startPlatform(t)
	first, second := attempt(t, "first.json", "a", 1), attempt(t, "second.json", "b", 2)
	if first.Namespace == second.Namespace || first.ServiceUID == second.ServiceUID {
		t.Fatal("shop attempts overlap")
	}
	first.ExpiresAt = time.Now().Add(4 * time.Minute).UTC()
	publish(t, p, first)
	orders(t, client, p.member, "", http.StatusOK)
	orders(t, client, p.member, "boots", http.StatusCreated)
	checkOrder(t, client, p.member, "boots")
	orders(t, client, "", "", http.StatusForbidden)
	orders(t, client, p.outsider, "", http.StatusForbidden)
	p.revoked.Store(true)
	orders(t, client, p.member, "", http.StatusForbidden)
	p.revoked.Store(false)
	checkOrder(t, client, p.member, "boots")
	t.Log("verified trusted TLS, member, anonymous, outsider and revoked access")

	svc := &p.service
	old, err := svc.Routes.Lookup(t.Context(), svc.Gateway, routeName)
	if err != nil || !old.Ready {
		t.Fatal("initial route not ready", err)
	}
	runner := startRunner(t)
	second.ExpiresAt = time.Now().Add(45 * time.Second).UTC()
	publish(t, p, second)
	if err = svc.Cancel(context.WithValue(t.Context(), jobKey{}, first)); !errors.Is(err, preview.ErrConflict) {
		t.Fatal("unexpected stale cancellation result", err)
	}
	if err = svc.Routes.Delete(t.Context(), old.Route, old.Version); !errors.Is(err, preview.ErrConflict) {
		t.Fatal("stale Kubernetes delete preconditions failed", err)
	}
	orders(t, client, p.member, "coat", http.StatusCreated)
	checkOrder(t, client, p.member, "coat")
	t.Log("same URL switched isolated orders and rejected stale cancellation and delete")

	if err = runner.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if err = runner.Wait(); err == nil || runner.ProcessState.Success() {
		t.Fatal("runner did not terminate")
	}
	checkOrder(t, client, p.member, "coat")
	time.Sleep(time.Until(second.ExpiresAt))
	orders(t, client, p.member, "", http.StatusForbidden)
	current, err := svc.Routes.Lookup(t.Context(), svc.Gateway, routeName)
	if err != nil || !current.Ready || current.Route.Generation != second.Generation {
		t.Fatal("expiry must deny access before route cleanup", err)
	}
	if err = svc.Reconcile(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err = svc.Reconcile(t.Context()); err != nil {
		t.Fatal(err)
	}
	current, err = svc.Routes.Lookup(t.Context(), svc.Gateway, routeName)
	if err != nil || current != (preview.Observation{}) {
		t.Fatal("route still present after cleanup", err)
	}
	t.Log("verified runner loss, independent expiry and idempotent cleanup")
}

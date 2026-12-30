//go:build integration

package integration

import (
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/craigh33/bothy/internal/app"
)

type functionSuite struct {
	dir, bin, home string
}

type receiptResult struct {
	Status   int `json:"status"`
	Response struct {
		Order      string `json:"order"`
		Receipt    string `json:"receipt"`
		Duplicate  bool   `json:"duplicate"`
		Count      int    `json:"count"`
		Quarantine string `json:"quarantine"`
	} `json:"response"`
}

func TestComposeFunctions(t *testing.T) {
	if os.Getenv("BOTHY_TEST_COMPOSE") != "1" || os.Getenv("RUNNER_TEMP") == "" {
		t.Skip("requires a disposable Docker runner")
	}
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS("../../examples/function")); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(os.Getenv("RUNNER_TEMP"), "bothy")
	home := t.TempDir()
	t.Setenv("BOTHY_HOME", home)
	runKind(t, dir, bin, "up")
	t.Cleanup(func() { runKind(t, dir, bin, "down") })
	runKind(t, dir, bin, "wait", "--timeout", "45s")
	suite := functionSuite{dir: dir, bin: bin, home: home}
	t.Run("duplicate", suite.duplicate)
	t.Run("quarantine", suite.quarantine)
	t.Run("interactive", suite.interactive)
	t.Run("crash", suite.crash)
	t.Run("lambda", suite.lambda)
}

func (s functionSuite) duplicate(t *testing.T) {
	result := s.invokeReceipt(t, "receipts", "events/order.json")
	if result.Status != http.StatusOK || result.Response.Duplicate || result.Response.Count != 1 ||
		result.Response.Order != "order-41" || !strings.HasPrefix(result.Response.Receipt, "receipts/") {
		t.Fatal(result)
	}
	repeated := s.invokeReceipt(t, "events", "events/cloud.json")
	if !repeated.Response.Duplicate || repeated.Response.Receipt != result.Response.Receipt ||
		repeated.Response.Count != 1 {
		t.Fatal(repeated)
	}
}

func (s functionSuite) quarantine(t *testing.T) {
	result := s.invokeReceipt(t, "receipts", "events/missing.json")
	if result.Status != http.StatusAccepted || !strings.HasPrefix(result.Response.Quarantine, "quarantine/") {
		t.Fatal(result)
	}
}

func (s functionSuite) interactive(t *testing.T) {
	w, err := app.Project(s.home, s.dir, "")
	if err != nil {
		t.Fatal(err)
	}
	p, err := app.Prepare(w, app.Invoke, map[string]string{app.Service: "receipts", "input": "events/order.json"})
	if err != nil {
		t.Fatal(err)
	}
	result, err := (app.Client{Home: s.home, Binary: s.bin}).Run(t.Context(), p, app.RunOptions{Confirmed: true})
	if err != nil || !strings.Contains(result.Output, `"order": "order-41"`) {
		t.Fatal(result.Output, err)
	}
}

func (s functionSuite) crash(t *testing.T) {
	const crash = "events/crash.json"
	cmd := exec.Command(s.bin, "invoke", "receipts", crash)
	cmd.Dir = s.dir
	if output, err := cmd.CombinedOutput(); err == nil ||
		!strings.Contains(string(output), "no function response") {
		t.Fatal(string(output), err)
	}
	runKind(t, s.dir, s.bin, "down")
	runKind(t, s.dir, s.bin, "up")
	runKind(t, s.dir, s.bin, "wait", "--timeout", "45s")
	result := s.invokeReceipt(t, "receipts", crash)
	if !result.Response.Duplicate || result.Response.Order != "order-42" {
		t.Fatal(result)
	}
}

func (s functionSuite) lambda(t *testing.T) {
	runKind(t, s.dir, s.bin, "down")
	runKind(t, s.dir, s.bin, "up", "--profile", "lambda")
	var ports map[string]string
	if err := json.Unmarshal([]byte(runKind(t, s.dir, s.bin, "ports", "--json")), &ports); err != nil {
		t.Fatal(err)
	}
	client := http.Client{
		Timeout:       time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	for attempt := range 40 {
		resp, err := client.Get("http://" + ports["echo:8080"] + "/")
		if err == nil {
			_ = resp.Body.Close()
			break
		}
		if attempt == 39 {
			t.Fatalf("Lambda emulator never answered HTTP: %v", err)
		}
		time.Sleep(250 * time.Millisecond)
	}
	out := runKind(t, s.dir, s.bin, "invoke", "echo", "events/order.json", "--json")
	var result struct {
		Response struct {
			StatusCode int    `json:"statusCode"`
			Body       string `json:"body"`
		} `json:"response"`
	}
	if err := json.Unmarshal([]byte(out), &result); err != nil || result.Response.StatusCode != http.StatusOK ||
		!strings.Contains(result.Response.Body, "requestId") {
		t.Fatal(out, err)
	}
}

func (s functionSuite) invokeReceipt(t *testing.T, service, fixture string) receiptResult {
	t.Helper()
	var result receiptResult
	out := runKind(t, s.dir, s.bin, "invoke", service, fixture, "--json")
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatal(out, err)
	}
	return result
}

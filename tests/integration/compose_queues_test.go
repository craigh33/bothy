//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/cloud/emulator"
	"github.com/craigh33/bothy/internal/cloud/queue"
	"github.com/craigh33/bothy/internal/host/store"
)

func TestComposeQueues(t *testing.T) {
	if os.Getenv("BOTHY_TEST_COMPOSE") != "1" || os.Getenv("RUNNER_TEMP") == "" {
		t.Skip("requires a disposable Docker runner")
	}
	s := functionSuite{dir: t.TempDir(), home: t.TempDir(), bin: filepath.Join(os.Getenv("RUNNER_TEMP"), "bothy")}
	if err := os.CopyFS(s.dir, os.DirFS("../../examples/function")); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(
		filepath.Join(s.dir, ".bothy", "queues.yaml"),
		filepath.Join(s.dir, ".bothy", "bothy.yaml"),
	); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BOTHY_HOME", s.home)
	t.Cleanup(func() { runKind(t, s.dir, s.bin, "down") })
	runKind(t, s.dir, s.bin, "up")
	for _, service := range []string{"echo", "events", "receipts"} {
		t.Run(service, func(t *testing.T) {
			s.send(t, service, "events/order.json")
			if r := s.poll(t, service); r.Outcome != queue.Delivered || r.Attempts != 1 {
				t.Fatal(r)
			}
			s.send(t, service, "events/missing.json")
			r := s.poll(t, service)
			if r.Outcome != queue.Quarantined || r.Attempts != 3 {
				t.Fatal(r)
			}
			s.checkPoison(t, service, r.Destination)
			if idle := s.pollOnce(t, service); idle.Outcome != queue.Idle {
				t.Fatal(idle)
			}
		})
	}
	t.Run("retry", func(t *testing.T) {
		s.send(t, "receipts", "events/retry.json")
		if r := s.poll(t, "receipts"); r.Outcome != queue.Delivered || r.Attempts != 2 {
			t.Fatal(r)
		}
	})
	t.Run("foreground", s.foreground)
}

func (s functionSuite) send(t *testing.T, service, fixture string) {
	t.Helper()
	var r queue.Result
	if err := json.Unmarshal(
		[]byte(runKind(t, s.dir, s.bin, "publish", service, fixture, "--json")),
		&r,
	); err != nil || r.Outcome != queue.Published ||
		r.Service != service {
		t.Fatal(r, err)
	}
}

func (s functionSuite) pollOnce(t *testing.T, service string) queue.Result {
	t.Helper()
	var r queue.Result
	if err := json.Unmarshal(
		[]byte(runKind(t, s.dir, s.bin, "listen", service, "--once", "--json")),
		&r,
	); err != nil ||
		r.Service != service {
		t.Fatal(r, err)
	}
	return r
}

func (s functionSuite) poll(t *testing.T, service string) queue.Result {
	t.Helper()
	for range 10 {
		r := s.pollOnce(t, service)
		if r.Outcome != queue.Idle {
			return r
		}
		time.Sleep(300 * time.Millisecond)
	}
	t.Fatal("published message did not arrive")
	return queue.Result{}
}

func (s functionSuite) checkPoison(t *testing.T, service, destination string) {
	t.Helper()
	w, err := app.Project(s.home, s.dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = w.ComposeStatus(t.Context()); err != nil {
		t.Fatal(err)
	}
	trigger := *w.State.Compose.Functions[service].Trigger
	if destination != trigger.Poison() {
		t.Fatal("incorrect poison destination")
	}
	var key []byte
	if trigger.Provider == queue.Azurite {
		path := filepath.Join(w.DataDir, "azurite-queue-key.json")
		data, readErr := os.ReadFile(path)
		if readErr != nil || store.Private(path, false) != nil || json.Unmarshal(data, &key) != nil {
			t.Fatal("missing private Azure account")
		}
	}
	if trigger.Provider == queue.PubSub {
		trigger.Subscription = destination
		trigger.Topic = destination
	} else {
		trigger.Queue = destination
	}
	port := w.State.Ports[trigger.Service()+":"+strconv.Itoa(trigger.Port())].Local
	b, err := emulator.Queue(trigger, port, key)
	if err != nil {
		t.Fatal(err)
	}
	for range 10 {
		m, pullErr := b.Pull(t.Context())
		if pullErr != nil {
			t.Fatal(pullErr)
		}
		if m.ID == "" {
			time.Sleep(300 * time.Millisecond)
			continue
		}
		if string(m.Body) != `{"item":"coffee"}` {
			t.Fatal("poison payload changed")
		}
		if err = b.Acknowledge(t.Context(), m); err != nil {
			t.Fatal(err)
		}
		return
	}
	t.Fatal("poison queue empty")
}

func (s functionSuite) foreground(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, s.bin, "listen", "events", "--json")
	cmd.Dir = s.dir
	reader, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); _ = cmd.Wait() }()
	dec := json.NewDecoder(reader)
	for range 2 {
		s.send(t, "events", "events/order.json")
		var r queue.Result
		if err = dec.Decode(&r); err != nil || r.Outcome != queue.Delivered {
			t.Fatal(r, err)
		}
	}
}

package workspace

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/craigh33/bothy/internal/host/store"
)

func TestStopWatch(t *testing.T) {
	w := Workspace{Home: t.TempDir(), File: "bothy.yaml"}
	lock, err := w.Open("review", "", true)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	session, cancel := context.WithCancel(t.Context())
	defer cancel()
	closeWatch, err := w.listenStop(cancel)
	if err != nil {
		t.Fatal(err)
	}
	defer closeWatch()
	w.State = State{
		Phase: phaseWatching, WatchID: w.selection.watchID,
		Environment: "review", Namespace: w.Namespace, Path: w.File,
	}
	if err = store.Save(w.StatePath, w.State); err != nil {
		t.Fatal(err)
	}
	client := Workspace{Home: w.Home, File: w.File}
	if _, err = client.Open("review", w.Namespace, false); err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithTimeout(t.Context(), 3*time.Second)
	defer stop()
	done := make(chan error, 1)
	go func() { done <- client.StopWatch(ctx) }()
	select {
	case <-session.Done():
	case err = <-done:
		t.Fatalf("stop returned before the request reached dev: %v", err)
	case <-ctx.Done():
		t.Fatal("dev did not receive the stop request")
	}
	w.State.Phase = phaseWatchEnded
	if err = store.Save(w.StatePath, w.State); err != nil {
		t.Fatal(err)
	}
	select {
	case err = <-done:
		t.Fatalf("stop returned while launch was still locked: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	if err = lock.Close(); err != nil {
		t.Fatal(err)
	}
	if err = <-done; err != nil {
		t.Fatal(err)
	}
}

func TestStopWatchSnapshot(t *testing.T) {
	for _, tc := range []struct {
		name, id, current string
	}{
		{"new session", "previous", "successor"},
		{"legacy session", "", ""},
		{"invalid identifier", "../other", "../other"},
		{"regular file", "wrong-file", "wrong-file"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := Workspace{Home: t.TempDir(), File: "bothy.yaml"}
			lock, err := w.Open("", "", true)
			if err != nil {
				t.Fatal(err)
			}
			defer lock.Close()
			w.State = State{Phase: phaseWatching, Namespace: w.Namespace, WatchID: tc.id}
			saved := w.State
			saved.WatchID = tc.current
			if err = store.Save(w.StatePath, saved); err != nil {
				t.Fatal(err)
			}
			file := w.watchPipe("wrong-file")
			if err = os.WriteFile(file, []byte("untouched"), 0600); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			if err = w.StopWatch(ctx); err == nil || errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("expected immediate rejection, got %v", err)
			}
			if data, err := os.ReadFile(file); err != nil || string(data) != "untouched" {
				t.Fatalf("unexpected write: %q, %v", data, err)
			}
		})
	}
}

func TestStopWatchStale(t *testing.T) {
	w := Workspace{Home: t.TempDir(), File: "bothy.yaml"}
	lock, err := w.Open("", "", true)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	w.State = State{Phase: phaseWatching, Namespace: w.Namespace, WatchID: "stale"}
	if err = store.Save(w.StatePath, w.State); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if err = w.StopWatch(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected deadline while locked, got %v", err)
	}
	if err = lock.Close(); err != nil {
		t.Fatal(err)
	}
	if err = w.StopWatch(t.Context()); err != nil {
		t.Fatalf("stale state with no active watcher: %v", err)
	}
}

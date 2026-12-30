package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/craigh33/bothy/internal/host/store"
	"github.com/craigh33/bothy/internal/workspace"
	"github.com/craigh33/bothy/internal/workspace/status"
)

func TestWait(t *testing.T) {
	w := savedWorkspace(t, t.TempDir(), "preview")
	w.State.Phase = "starting"
	w.State.CleanupPending = true
	if err := store.Save(w.StatePath, w.State); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	got, err := Wait(ctx, w)
	if !errors.Is(err, context.DeadlineExceeded) || got.Outcome != "timeout" || !got.CleanupPending ||
		got.Context != "kind-bothy-test" || got.EndpointsReady || got.WorkloadsReady {
		t.Fatal(got, err)
	}
	ctx, stop := context.WithCancel(t.Context())
	stop()
	got, err = Wait(ctx, w)
	if !errors.Is(err, context.Canceled) || got.Outcome != "cancelled" {
		t.Fatal(got, err)
	}
	other := w.State
	other.Cluster = "other"
	if err = store.Save(w.StatePath, other); err != nil {
		t.Fatal(err)
	}
	if got, err = Wait(t.Context(), w); err == nil || !strings.Contains(got.Reason, "changed") {
		t.Fatal(got, err)
	}
}

func TestBlockedWorkload(t *testing.T) {
	s := workspace.State{Selected: []string{"api"}, Addons: []string{"postgres"}}
	rows := []status.Service{{Name: "api", Status: "Ready"}}
	if got := blockedWorkload(s, rows); !strings.Contains(got, "postgres") {
		t.Fatal(got)
	}
	rows = append(rows, status.Service{Name: "postgres", Status: "CrashLoopBackOff"})
	if got := blockedWorkload(s, rows); !strings.Contains(got, "postgres") {
		t.Fatal(got)
	}
	rows[1].Status = "Ready"
	rows[0].Status = "PortOffline"
	if got := blockedWorkload(s, rows); got != "" {
		t.Fatal(got)
	}
}

func TestWaitApproval(t *testing.T) {
	w := savedWorkspace(t, t.TempDir(), "preview")
	w.State.Phase = "starting"
	w.State.ApprovalID = "first"
	if err := store.Save(w.StatePath, w.State); err != nil {
		t.Fatal(err)
	}
	denied := errors.New("approval revoked")
	w.Approval = func() error { return denied }
	if result, err := Wait(t.Context(), w); !errors.Is(err, denied) || result.Outcome != "failed" {
		t.Fatal("ignored revocation", result, err)
	}
	w.Approval = func() error { return nil }
	w.State.ApprovalID = "different"
	if result, err := Wait(t.Context(), w); err == nil || !strings.Contains(result.Reason, "changed") {
		t.Fatal("changed saved approval", result, err)
	}
}

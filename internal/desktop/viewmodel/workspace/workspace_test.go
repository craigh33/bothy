package workspace

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/host/store"
	"github.com/craigh33/bothy/internal/workspace"
	"github.com/craigh33/bothy/internal/workspace/status"
	"github.com/craigh33/bothy/tests/mocks"
)

type eventQueue chan func()

func (q eventQueue) next(t *testing.T) func() {
	t.Helper()
	select {
	case update := <-q:
		return update
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for a UI update")
		return nil
	}
}

func testModel(t *testing.T) (*Workspace, workspace.Workspace, eventQueue) {
	t.Helper()
	home := t.TempDir()
	file := filepath.Join(t.TempDir(), "bothy.yaml")
	const spec = "name: shop\nprojects: {api: {image: nginx}, web: {image: nginx}}\n"
	if err := os.WriteFile(file, []byte(spec), 0600); err != nil {
		t.Fatal(err)
	}
	w, err := app.Project(home, file, "review")
	if err != nil {
		t.Fatal(err)
	}
	queue := make(eventQueue, 10)
	m := NewWorkspace(app.Client{Home: home}, func(update func()) { queue <- update }, func() {})
	t.Cleanup(m.Close)
	return m, w, queue
}

func TestOpen(t *testing.T) {
	m, w, q := testModel(t)
	m.Open(w)
	first := q.next(t)
	if m.Current.File != "" || m.Busy == "" {
		t.Fatal("worker published state outside the UI callback")
	}
	other, err := app.Project(w.Home, w.File, "other")
	if err != nil {
		t.Fatal(err)
	}
	m.Open(other)
	q.next(t)()
	first()
	if m.Current.Owner != other.Owner || m.Selection == nil || m.Busy != "" || m.Problem != "" {
		t.Fatal("stale result displaced current workspace", m.Current.Owner, m.Problem)
	}
	m.History["web"] = []status.Usage{{CPU: 1}}
	w.Owner = "wrong"
	m.Open(w)
	q.next(t)()
	if m.Problem == "" || m.Current.Owner != other.Owner || len(m.History["web"]) != 1 {
		t.Fatal("opening an invalid workspace lost the last successful result")
	}
	w.Owner = workspace.ID(w.File, w.State.Environment)
	m.Open(w)
	q.next(t)()
	if m.Problem != "" || m.Current.Owner != w.Owner || len(m.History) != 0 {
		t.Fatal("workspace switch retained old state", m.Problem)
	}
}

func TestSelect(t *testing.T) {
	m, w, q := testModel(t)
	m.Open(w)
	q.next(t)()
	m.Snapshot.Logs = []string{"old logs"}
	m.Refresh()
	first := q.next(t)
	m.Refresh()
	m.Select("web", app.Events)
	if len(m.Snapshot.Logs) != 0 {
		t.Fatal("showed previous service logs")
	}
	second := q.next(t)
	m.Select("api", app.Logs)
	q.next(t)()
	first()
	second()
	if m.Selected != "api" || m.View != app.Logs || m.Snapshot.Selected != -1 {
		t.Fatal("stale response changed selection")
	}
	m.Refresh()
	late := q.next(t)
	m.changed = func() { t.Fatal("notified after close") }
	m.Close()
	late()
	m.Refresh()
	m.Select("web", app.Metrics)
}

func TestRefresh(t *testing.T) {
	m, w, q := testModel(t)
	m.Open(w)
	q.next(t)()
	before := m.Snapshot.Updated
	if err := os.WriteFile(w.StatePath, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	m.Refresh()
	q.next(t)()
	if m.Problem == "" || m.Snapshot.Err == nil || m.Snapshot.Updated != before || m.Selection == nil {
		t.Fatal("lost the last snapshot or hid a failed refresh", m.Problem)
	}
	if err := store.Save(w.StatePath, w.State); err != nil {
		t.Fatal(err)
	}
	m.Refresh()
	q.next(t)()
	if m.Problem != "" || m.Snapshot.Err != nil {
		t.Fatal("refresh did not recover", m.Problem)
	}
}

func TestOpenOffline(t *testing.T) {
	m, w, q := testModel(t)
	w.State.Path, w.State.Namespace = w.File, w.Namespace
	w.State.Runtime, w.State.Cluster = "kubeconfig", "test"
	w.State.ClusterID, w.State.Kubeconfig = "stub", filepath.Join(w.Home, "config")
	w.State.Phase = "running"
	if err := store.Save(w.StatePath, w.State); err != nil {
		t.Fatal(err)
	}
	w.Commands = &mocks.MockRunner{OutputFunc: func(*exec.Cmd) (string, error) {
		return "", errors.New("cluster unavailable")
	}}
	m.Open(w)
	q.next(t)()
	if !strings.Contains(m.Problem, "cluster unavailable") || m.Current.State.Phase != "running" ||
		m.Selection == nil || len(m.Selection.Rows) != 2 {
		t.Fatal("offline workspace should still show projects", m.Problem)
	}
}

func TestWatchFailure(t *testing.T) {
	m, w, q := testModel(t)
	m.Open(w)
	q.next(t)()
	s := app.Snapshot{State: w.State, Updated: time.Now()}
	s.State.Phase, s.State.WatchConfig = "watching", true
	m.receive(w, s, nil, false)
	m.Notice = "Config watch enabled."
	s.State.Phase = "failed"
	for range 2 {
		m.receive(w, s, nil, false)
		if m.Notice != "" || !strings.Contains(m.Problem, "Launch failed") {
			t.Fatal("failed watch still appeared active", m.Notice, m.Problem)
		}
	}
	m.receive(w, app.Snapshot{Err: errors.New("state unreadable")}, nil, false)
	if !strings.Contains(m.Problem, "Launch failed") || !strings.Contains(m.Problem, "state unreadable") {
		t.Fatal("unreadable state masked the failure", m.Problem)
	}
	s.State.Phase = "watching"
	m.receive(w, s, nil, false)
	if m.Problem != "" {
		t.Fatal("old failure persisted after recovery", m.Problem)
	}
	m.Notice = "Config watch enabled."
	s.State.Phase = "watch ended"
	m.receive(w, s, nil, false)
	if m.Notice != "" || m.Problem != "" {
		t.Fatal("ended watch retained obsolete notices", m.Notice, m.Problem)
	}
}

func TestTransition(t *testing.T) {
	m, w, q := testModel(t)
	m.Open(w)
	q.next(t)()
	requests := make(chan workspace.Transition, 1)
	m.transition = func(change workspace.Transition) error {
		requests <- change
		return nil
	}
	reviewed := m.Current
	reviewed.State.WatchID = "old"
	m.Transition(workspace.Start, reviewed)
	if m.Problem == "" || m.Busy != "" {
		t.Fatal("accepted another session")
	}
	reviewed = m.Current
	reviewed.File += ".moved"
	m.Transition(workspace.Start, reviewed)
	if m.Problem == "" || m.Busy != "" {
		t.Fatal("accepted another workspace")
	}
	m.Transition(workspace.Start, m.Current)
	if m.Busy == "" {
		t.Fatal("not marked busy")
	}
	m.Toggle(0)
	m.Transition(workspace.Start, m.Current)
	q.next(t)()
	if m.Busy != "" || m.Notice == "" || m.Selection.Changed() || len(requests) != 1 {
		t.Fatal("did not serialize lifecycle operations")
	}
	change := <-requests
	if change.Namespace != w.Namespace || change.File != w.File || change.Action != workspace.Start {
		t.Fatal(change)
	}
	q.next(t)()
	m.Current.State.Phase = "running"
	m.History["api"] = []status.Usage{{CPU: 10}}
	m.Transition(workspace.Restart, m.Current)
	q.next(t)()
	if len(m.History) != 0 || (<-requests).Action != workspace.Restart {
		t.Fatal("workspace restart retained the previous launch's samples")
	}
	q.next(t)()
	m.transition = func(workspace.Transition) error { return errors.New("workspace changed") }
	m.Transition(workspace.Start, m.Current)
	q.next(t)()
	q.next(t)()
	if m.Problem != "workspace changed" || m.Busy != "" || m.Notice != "" {
		t.Fatal("failed action was hidden by automatic refresh", m.Problem)
	}
}

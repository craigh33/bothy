package preview_test

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/craigh33/bothy/internal/host/store"
	"github.com/craigh33/bothy/internal/preview"
	mocks "github.com/craigh33/bothy/tests/mocks/preview"
)

func (f *fixture) replace() {
	f.run.Generation++
	f.run.Revision = "rev-b"
	f.run.Attempt.ID = "b"
	f.run.Attempt.Claim = strings.Repeat("b", 32)
	f.run.Attempt.NamespaceUID = "namespace-b"
	f.run.Namespace, f.run.ServiceUID = "bothy-b", "service-b"
	f.run.ExpiresAt = f.clock.Add(time.Hour)
}

func TestPublishReplacement(t *testing.T) {
	f := setup(t)
	f.publish(t)
	f.publish(t)
	if len(f.routes.PutCalls()) != 1 {
		t.Fatal("replaying a publish changed the route")
	}
	previous := f.run
	old := f.service
	started, release := make(chan struct{}), make(chan struct{})
	old.Platform = &mocks.MockPlatform{ResolveFunc: func(context.Context) (preview.Run, error) {
		close(started)
		<-release
		return previous, nil
	}}
	cancelled := make(chan error, 1)
	go func() { cancelled <- old.Cancel(t.Context()) }()
	<-started
	f.replace()
	url, publishErr := f.service.Publish(t.Context())
	close(release)
	if err := <-cancelled; !errors.Is(err, preview.ErrConflict) || len(f.routes.DeleteCalls()) != 0 {
		t.Fatalf("stale cancellation reached the route: %v", err)
	}
	if publishErr != nil || url != "https://"+host {
		t.Fatalf("replacement returned %q, %v", url, publishErr)
	}
	newRun := f.run
	f.run = previous
	if _, err := f.service.Publish(t.Context()); !errors.Is(err, preview.ErrConflict) {
		t.Fatalf("stale replay accepted: %v", err)
	}
	if got, err := f.service.Authorize(t.Context(), host); err != nil || got != newRun {
		t.Fatalf("lost replacement: %+v, %v", got, err)
	}
}

func TestPublishLockDeadline(t *testing.T) {
	f := setup(t)
	lock, err := store.Lock(filepath.Join(f.service.Directory, "pr-42-shop.lock"), true)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := f.service.Publish(ctx)
		done <- err
	}()
	select {
	case err = <-done:
		if !errors.Is(err, context.DeadlineExceeded) || len(f.routes.PutCalls()) != 0 {
			t.Fatalf("publish behind a locked route returned %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("publish ignored the deadline waiting for the writer")
	}
}

func TestPublishInterrupted(t *testing.T) {
	f := setup(t)
	install := f.routes.PutFunc
	f.routes.PutFunc = func(ctx context.Context, route preview.Route, expected preview.Version) error {
		if err := install(ctx, route, expected); err != nil {
			return err
		}
		f.live.Ready = false
		return context.DeadlineExceeded
	}
	if _, err := f.service.Publish(t.Context()); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("lost write response: %v", err)
	}
	f.deny(t)
	if _, err := f.service.Publish(t.Context()); !errors.Is(err, preview.ErrPending) {
		t.Fatalf("unaccepted route: %v", err)
	}
	f.live.Ready = true
	f.publish(t)
	if len(f.routes.PutCalls()) != 1 {
		t.Fatal("lost response caused duplicate write")
	}
}

func TestCancel(t *testing.T) {
	f := setup(t)
	f.publish(t)
	original := f.run
	for _, change := range []func(*preview.Run){
		func(r *preview.Run) { r.Owner = "another" },
		func(r *preview.Run) { r.Attempt.NamespaceUID = "other" },
		func(r *preview.Run) { r.Attempt.Claim = strings.Repeat("b", 32) },
		func(r *preview.Run) { r.ExpiresAt = r.ExpiresAt.Add(time.Hour) },
		func(r *preview.Run) { r.ServiceUID = "other" },
	} {
		f.run = original
		change(&f.run)
		if err := f.service.Cancel(t.Context()); !errors.Is(err, preview.ErrConflict) {
			t.Fatalf("foreign cancellation: %v", err)
		}
		if _, err := f.service.Publish(t.Context()); !errors.Is(err, preview.ErrConflict) {
			t.Fatalf("same generation replaced: %v", err)
		}
	}
	f.run = original
	for range 2 {
		if err := f.service.Cancel(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	f.deny(t)
	if _, err := f.service.Publish(t.Context()); !errors.Is(err, preview.ErrConflict) {
		t.Fatalf("cancelled generation was revived: %v", err)
	}
	if len(f.routes.DeleteCalls()) != 1 {
		t.Fatal("expected one delete")
	}
}

func TestReconcileAfterRunnerExit(t *testing.T) {
	f := setup(t)
	runner, exit := context.WithCancel(t.Context())
	_, err := f.service.Publish(runner)
	exit()
	if err != nil {
		t.Fatal(err)
	}
	f.platform.ResolveFunc = func(context.Context) (preview.Run, error) {
		t.Fatal("expiry relied on the departed runner")
		return preview.Run{}, preview.ErrDenied
	}
	worker := f.service
	f.clock = f.run.ExpiresAt.Add(-time.Second)
	if err = worker.Reconcile(t.Context()); err != nil || len(f.routes.DeleteCalls()) != 0 {
		t.Fatalf("premature cleanup: %v", err)
	}
	f.clock = f.run.ExpiresAt
	f.deny(t)
	remove := f.routes.DeleteFunc
	f.routes.DeleteFunc = func(context.Context, preview.Route, preview.Version) error {
		return context.DeadlineExceeded
	}
	if err = worker.Reconcile(t.Context()); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("cleanup failure: %v", err)
	}
	f.deny(t)
	f.routes.DeleteFunc = remove
	if err = worker.Reconcile(t.Context()); err != nil || f.live != (preview.Observation{}) {
		t.Fatalf("cleanup retry: %v", err)
	}
}

func TestReconcileDelayedDelete(t *testing.T) {
	f := setup(t)
	f.publish(t)
	f.clock = f.run.ExpiresAt
	remove := f.routes.DeleteFunc
	f.routes.DeleteFunc = func(context.Context, preview.Route, preview.Version) error {
		return context.DeadlineExceeded
	}
	if err := f.service.Reconcile(t.Context()); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("delete failure: %v", err)
	}
	late := f.routes.DeleteCalls()[0]
	f.replace()
	f.publish(t)
	if late.Expected.UID != f.live.Version.UID || late.Expected.ResourceVersion == f.live.Version.ResourceVersion {
		t.Fatal("expected handover in place with a fresh version")
	}
	if err := remove(t.Context(), late.Route, late.Expected); !errors.Is(err, preview.ErrConflict) {
		t.Fatalf("delayed delete: %v", err)
	}
	if err := f.service.Reconcile(t.Context()); err != nil || len(f.routes.DeleteCalls()) != 1 {
		t.Fatalf("sweeper touched the replacement: %v", err)
	}
	if got, err := f.service.Authorize(t.Context(), host); err != nil || got != f.run {
		t.Fatalf("replacement unavailable: %+v, %v", got, err)
	}
}

func TestReconcileForeignRoute(t *testing.T) {
	f := setup(t)
	f.publish(t)
	f.clock = f.run.ExpiresAt
	f.live.Version.UID = "foreign"
	if err := f.service.Reconcile(t.Context()); !errors.Is(err, preview.ErrConflict) {
		t.Fatalf("foreign route: %v", err)
	}
	f.replace()
	if _, err := f.service.Publish(t.Context()); !errors.Is(err, preview.ErrConflict) {
		t.Fatalf("adopted foreign route: %v", err)
	}
	if len(f.routes.DeleteCalls()) != 0 || len(f.routes.PutCalls()) != 1 {
		t.Fatal("unexpected route writes")
	}
}

func TestReconcileUnconfirmedRoute(t *testing.T) {
	f := setup(t)
	install := f.routes.PutFunc
	f.routes.PutFunc = func(ctx context.Context, route preview.Route, expected preview.Version) error {
		if err := install(ctx, route, expected); err != nil {
			return err
		}
		return context.DeadlineExceeded
	}
	if _, err := f.service.Publish(t.Context()); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("create timeout: %v", err)
	}
	f.live.Version.UID = "unconfirmed"
	f.clock = f.run.ExpiresAt
	if err := f.service.Reconcile(t.Context()); !errors.Is(err, preview.ErrConflict) {
		t.Fatalf("unconfirmed resource: %v", err)
	}
	if len(f.routes.DeleteCalls()) != 0 {
		t.Fatal("deleted an unconfirmed resource")
	}
}

func TestAuthorizeDeadlineDuringLookup(t *testing.T) {
	f := setup(t)
	f.publish(t)
	f.platform.MembershipFunc = func(context.Context, string) (preview.Membership, error) {
		f.clock = f.run.ExpiresAt
		return f.member, nil
	}
	f.deny(t)
}

func TestAuthorizeHandover(t *testing.T) {
	f := setup(t)
	f.publish(t)
	f.platform.MembershipFunc = func(context.Context, string) (preview.Membership, error) {
		f.replace()
		f.publish(t)
		return f.member, nil
	}
	f.deny(t)
}

func TestManifest(t *testing.T) {
	f := setup(t)
	f.publish(t)
	data, err := json.Marshal(f.live.Route.Manifest())
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		APIVersion string `json:"apiVersion"`
		Kind       string `json:"kind"`
		Metadata   struct {
			Namespace   string            `json:"namespace"`
			Annotations map[string]string `json:"annotations"`
		} `json:"metadata"`
		Spec json.RawMessage `json:"spec"`
	}
	if err = json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.APIVersion != "gateway.networking.k8s.io/v1" || doc.Kind != "HTTPRoute" ||
		doc.Metadata.Namespace != "platform" || doc.Metadata.Annotations["bothy.dev/run"] != f.run.Attempt.Claim {
		t.Fatalf("unexpected HTTPRoute: %s", data)
	}
	want := `{"hostnames":["pr-42-shop.preview.example"],` +
		`"parentRefs":[{"name":"private","sectionName":"team-https"}],` +
		`"rules":[{"backendRefs":[{"name":"authorise","port":8443}]}]}`
	if string(doc.Spec) != want {
		t.Fatalf("unexpected routing spec: %s", doc.Spec)
	}
}

package preview_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/preview"
	mocks "github.com/craigh33/bothy/tests/mocks/preview"
)

const host = "pr-42-shop.preview.example"

type fixture struct {
	service  preview.Service
	platform mocks.MockPlatform
	routes   mocks.MockRoutes
	clock    time.Time
	run      preview.Run
	proof    preview.Protection
	member   preview.Membership
	live     preview.Observation
}

func setup(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{clock: time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)}
	f.run = preview.Run{
		Project: "shop", PR: 42, Generation: 12, Revision: "rev-a", Owner: "ci/shop",
		PolicyUID: "policy-shop", ExpiresAt: f.clock.Add(time.Hour),
		Attempt:   cluster.Attempt{ID: "a", Claim: strings.Repeat("a", 32), NamespaceUID: "namespace-a"},
		ClusterID: "staging", Namespace: "bothy-a", Service: "web", ServiceUID: "service-a", Port: 8080,
	}
	f.proof = preview.Protection{
		Project: f.run.Project, PolicyUID: f.run.PolicyUID, PrivateListener: true,
		CurrentAttempt: true, TargetVerified: true, IndependentExpiry: true,
	}
	f.member = preview.Membership{Subject: "sam", Project: f.run.Project, PolicyUID: f.run.PolicyUID, Member: true}
	f.platform.ResolveFunc = func(context.Context) (preview.Run, error) { return f.run, nil }
	f.platform.VerifyFunc = func(context.Context, preview.Run, preview.Gateway) (preview.Protection, error) {
		return f.proof, nil
	}
	f.platform.MembershipFunc = func(context.Context, string) (preview.Membership, error) { return f.member, nil }
	f.routes.LookupFunc = func(context.Context, preview.Gateway, string) (preview.Observation, error) {
		return f.live, nil
	}
	f.routes.PutFunc = func(_ context.Context, route preview.Route, expected preview.Version) error {
		if expected != f.live.Version {
			return preview.ErrConflict
		}
		f.live = preview.Observation{
			Route: route, Ready: true,
			Version: preview.Version{UID: "route-uid", ResourceVersion: strconv.FormatUint(route.Generation, 10)},
		}
		return nil
	}
	f.routes.DeleteFunc = func(_ context.Context, _ preview.Route, expected preview.Version) error {
		if expected != f.live.Version || expected.UID == "" {
			return preview.ErrConflict
		}
		f.live = preview.Observation{}
		return nil
	}
	f.service = preview.Service{
		Directory: t.TempDir(), Platform: &f.platform, Routes: &f.routes, Now: func() time.Time { return f.clock },
		Gateway: preview.Gateway{
			Domain: "preview.example", Name: "private", UID: "gw-uid", Namespace: "platform",
			Listener: "team-https", Proxy: "authorise", ProxyUID: "proxy-uid", Port: 8443,
		},
	}
	if err := os.Chmod(f.service.Directory, 0700); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *fixture) publish(t *testing.T) {
	t.Helper()
	if url, err := f.service.Publish(t.Context()); err != nil || url != "https://"+host {
		t.Fatalf("publish returned %q, %v", url, err)
	}
}

func (f *fixture) deny(t *testing.T) {
	t.Helper()
	if run, err := f.service.Authorize(
		t.Context(),
		host,
	); !errors.Is(err, preview.ErrDenied) ||
		run != (preview.Run{}) {
		t.Fatalf("expected no destination, got %+v, %v", run, err)
	}
}

func TestAuthorize(t *testing.T) {
	f := setup(t)
	f.publish(t)
	if run, err := f.service.Authorize(t.Context(), host); err != nil || run != f.run {
		t.Fatalf("member got %+v, %v", run, err)
	}
	member := f.member
	for _, tc := range []struct {
		name  string
		alter func(*preview.Membership)
	}{
		{"anonymous", func(m *preview.Membership) { m.Subject = "" }},
		{"outsider", func(m *preview.Membership) { m.Project = "another" }},
		{"revoked", func(m *preview.Membership) { m.Member = false }},
		{"wrong policy", func(m *preview.Membership) { m.PolicyUID = "public" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f.member = member
			tc.alter(&f.member)
			f.deny(t)
		})
	}
	f.member = member
	f.platform.MembershipFunc = func(context.Context, string) (preview.Membership, error) {
		return member, context.DeadlineExceeded
	}
	f.deny(t)
}

func TestAuthorizeIgnoresCheckout(t *testing.T) {
	f := setup(t)
	checkout := t.TempDir()
	t.Chdir(checkout)
	for _, file := range []string{"bothy.yaml", "values.yaml", "hook.sh"} {
		if err := os.WriteFile(filepath.Join(checkout, file), []byte("audience: public"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("BOTHY_PREVIEW_AUDIENCE", "public")
	f.publish(t)
	f.member.Member = false
	f.deny(t)
	f.member.Member = true
	for _, wrong := range []string{"pr-42-shop.outside.example", "../bad.preview.example", "pr-4-shop.preview.example"} {
		if _, err := f.service.Authorize(t.Context(), wrong); !errors.Is(err, preview.ErrDenied) {
			t.Fatalf("unexpected access for %q: %v", wrong, err)
		}
	}
}

func TestPublishProtection(t *testing.T) {
	for _, tc := range []struct {
		name  string
		alter func(*fixture)
	}{
		{"unconfigured", func(f *fixture) { f.service.Platform = nil }},
		{"no gateway", func(f *fixture) { f.service.Routes = nil }},
		{"wildcard", func(f *fixture) { f.service.Gateway.Domain = "*.public" }},
		{"no listener", func(f *fixture) { f.proof.PrivateListener = false }},
		{"superseded job", func(f *fixture) { f.proof.CurrentAttempt = false }},
		{"no expiry worker", func(f *fixture) { f.proof.IndependentExpiry = false }},
		{"no backend proof", func(f *fixture) { f.proof.TargetVerified = false }},
		{"missing claim", func(f *fixture) { f.run.Attempt.Claim = "" }},
		{"missing uid", func(f *fixture) { f.run.ServiceUID = "" }},
		{"wrong project", func(f *fixture) { f.proof.Project = "unrelated" }},
		{"public policy", func(f *fixture) { f.run.PolicyUID = "public" }},
		{"past deadline", func(f *fixture) { f.run.ExpiresAt = f.clock }},
		{"unknown deadline", func(f *fixture) { f.run.ExpiresAt = time.Time{} }},
		{"host injection", func(f *fixture) { f.run.Project = "pr.invalid" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := setup(t)
			tc.alter(f)
			if url, err := f.service.Publish(t.Context()); !errors.Is(err, preview.ErrDenied) || url != "" {
				t.Fatalf("publish returned %q, %v", url, err)
			}
			if len(f.routes.PutCalls()) != 0 {
				t.Fatal("wrote a route without verified enforcement")
			}
		})
	}
}

func TestAuthorizeLiveProtection(t *testing.T) {
	for _, alter := range []func(*fixture){
		func(f *fixture) { f.proof.TargetVerified = false },
		func(f *fixture) { f.proof.IndependentExpiry = false },
		func(f *fixture) { f.proof.PrivateListener = false },
		func(f *fixture) { f.live.Version.UID = "another" },
		func(f *fixture) { f.live.Ready = false },
		func(f *fixture) { f.live.Route.Gateway.Proxy = "other" },
		func(f *fixture) { f.live.Route.Claim = "other" },
		func(f *fixture) { f.live = preview.Observation{} },
	} {
		f := setup(t)
		f.publish(t)
		alter(f)
		f.deny(t)
	}
}

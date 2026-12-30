package preview_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/craigh33/bothy/internal/preview"
	previewbroker "github.com/craigh33/bothy/internal/preview/broker"
)

func TestBrokerServe(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*fixture, *previewbroker.Request)
		want   string
	}{
		{"authorised", func(*fixture, *previewbroker.Request) {}, "publish"},
		{"revoked", func(f *fixture, _ *previewbroker.Request) { f.member.Member = false }, "denied"},
		{"expired", func(f *fixture, _ *previewbroker.Request) { f.clock = f.clock.Add(time.Hour) }, "denied"},
		{"stale", func(f *fixture, _ *previewbroker.Request) { f.run.Generation++ }, "denied"},
		{"replacement", func(f *fixture, _ *previewbroker.Request) { f.run.ServiceUID = "replacement" }, "denied"},
		{"audience", func(_ *fixture, r *previewbroker.Request) { r.Reviewed.Audience = "public" }, "denied"},
		{"absent", func(_ *fixture, r *previewbroker.Request) { r.Reviewed = nil }, "denied"},
		{"checkout", func(_ *fixture, r *previewbroker.Request) { r.File = "/other/bothy.yaml" }, "denied"},
		{"unprotected", func(f *fixture, _ *previewbroker.Request) { f.proof.IndependentExpiry = false }, "denied"},
		{"timeout", func(f *fixture, _ *previewbroker.Request) {
			f.routes.PutFunc = func(context.Context, preview.Route, preview.Version) error {
				return context.DeadlineExceeded
			}
		}, "unknown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := setup(t)
			req := previewbroker.Request{File: "/shop/bothy.yaml", Project: "api", Action: "review"}
			review := f.exchange(t, req)
			if review.Outcome != "review" || review.Offer.URL != "https://"+host ||
				review.Offer.Audience != "Shop reviewers" ||
				review.Offer.Target != "staging/bothy-a/web:8080" ||
				f.live.Ready {
				t.Fatalf("review: %+v", review)
			}
			req.Action = "publish"
			req.Reviewed = &review.Offer
			tc.change(f, &req)
			result := f.exchange(t, req)
			if result.Outcome != tc.want || f.live.Ready != (tc.want == "publish") {
				t.Fatalf("unexpected publish %+v", result)
			}
			if tc.want != "publish" && result.Offer != (previewbroker.Offer{}) {
				t.Fatal("unsuccessful response leaked a review")
			}
		})
	}
}

func (f *fixture) exchange(t *testing.T, req previewbroker.Request) previewbroker.Response {
	broker := preview.Broker{
		Select: func(_ context.Context, file, project string) (*preview.Service, string, error) {
			if file != "/shop/bothy.yaml" || project != "api" || !f.member.Member {
				return nil, "", errors.New("private policy error")
			}
			return &f.service, "Shop reviewers", nil
		},
	}
	t.Helper()
	var buf bytes.Buffer
	if err := json.NewEncoder(&buf).Encode(req); err != nil {
		t.Fatal(err)
	}
	if err := broker.Serve(t.Context(), &buf); err != nil {
		t.Fatal(err)
	}
	var result previewbroker.Response
	if err := json.NewDecoder(&buf).Decode(&result); err != nil {
		t.Fatal(err)
	}
	return result
}

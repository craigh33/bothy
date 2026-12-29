package previewbroker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"testing"
	"time"
)

func TestSend(t *testing.T) {
	offer := Offer{ID: "123", URL: "https://pr-42-shop.preview.example", Owner: "team", Audience: "Shop",
		Target: "cluster/ns/api:8080", Revision: "reviewed", ExpiresAt: time.Now().Add(time.Hour).Format(time.RFC3339)}
	for _, tc := range []struct {
		name    string
		outcome string
		change  func(*Offer)
		want    error
	}{
		{"same", "publish", func(*Offer) {}, nil},
		{"revoked", "denied", func(*Offer) {}, ErrDenied},
		{"pending", "pending", func(*Offer) {}, ErrPending},
		{"unknown", "unknown", func(*Offer) {}, ErrUnknown},
		{"changed", "publish", func(o *Offer) { o.ID = "124" }, ErrDenied},
		{"expiry", "publish", func(o *Offer) { o.ExpiresAt = time.Now().Add(-time.Minute).Format(time.RFC3339) }, ErrDenied},
		{"url", "publish", func(o *Offer) { o.URL = "http://localhost" }, ErrDenied},
		{"owner", "publish", func(o *Offer) { o.Owner = "invalid\n" }, ErrDenied},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var in, out bytes.Buffer
			result := Response{Outcome: tc.outcome, Offer: offer}
			tc.change(&result.Offer)
			if err := json.NewEncoder(&in).Encode(result); err != nil {
				t.Fatal(err)
			}
			req := Request{Action: "publish", Reviewed: &offer}
			got, err := req.send(struct {
				io.Reader
				io.Writer
			}{&in, &out})
			if !errors.Is(err, tc.want) || (err == nil && got != offer) || (err != nil && got != (Offer{})) {
				t.Fatalf("got %+v %v", got, err)
			}
		})
	}
}

func TestSendLostReply(t *testing.T) {
	for _, tc := range []struct {
		req  Request
		want error
	}{
		{Request{Action: "review"}, ErrDenied},
		{Request{Action: "publish", Reviewed: &Offer{}}, ErrUnknown},
	} {
		conn := struct {
			io.Reader
			io.Writer
		}{bytes.NewReader(nil), io.Discard}
		if got, err := tc.req.send(conn); !errors.Is(err, tc.want) || got != (Offer{}) {
			t.Fatalf("%s lost reply returned %+v, %v", tc.req.Action, got, err)
		}
	}
}

func TestPublish(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Publish(ctx, "", "", Offer{}); !errors.Is(err, ErrDenied) {
		t.Fatal(err)
	}
	if _, err := Review(ctx, "", ""); !errors.Is(err, ErrDenied) {
		t.Fatal(err)
	}
}

package cli

import (
	"context"
	"time"

	previewbroker "github.com/craigh33/bothy/internal/preview/broker"

	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/app/sharing"
)

func TestPreview(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "bothy.yaml")
	home := filepath.Join(dir, "missing-home")
	t.Setenv("BOTHY_HOME", home)
	t.Setenv("PATH", t.TempDir())
	data := "projects: {api: {image: nginx, preview: {url: https://pr-42.invalid}}, other: {image: nginx}}"
	if err := os.WriteFile(file, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	if err := (App{}).Run([]string{"preview", "api", "-f", file, "--json"}); err != nil {
		t.Fatal(err)
	}
	cmd := invocation{}
	cmd.opt.File = file
	var out bytes.Buffer
	if err := cmd.preview(
		"api",
		&out,
	); err != nil || strings.Count(out.String(), "Unknown") != 4 ||
		!strings.Contains(out.String(), "unverified") {
		t.Fatal(err, out.String())
	}
	cmd.asJSON = true
	out.Reset()
	if err := cmd.preview("api", &out); err != nil {
		t.Fatal(err)
	}
	var details map[string]any
	if err := json.Unmarshal(
		out.Bytes(),
		&details,
	); err != nil || details["url"] != "https://pr-42.invalid" || details["expired"] != nil || details["verified"] != false ||
		details["source"] != "configuration" {
		t.Fatal(details, err)
	}
	out.Reset()
	if err := cmd.plan(home, "", &out); err != nil || strings.Contains(out.String(), "pr-42.invalid") {
		t.Fatal(err, out.String())
	}
	if err := cmd.preview("other", &out); err == nil {
		t.Fatal("other project inherited the link")
	}
	if _, err := os.Stat(home); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("preview wrote state")
	}
}

func TestPreviewActions(t *testing.T) {
	file := filepath.Join(t.TempDir(), "bothy.yaml")
	data := "projects: {api: {image: nginx, preview: {url: https://preview.invalid, audience: Everyone, owner: user, expiresAt: '2010-01-01T00:00:00Z'}}}"
	if err := os.WriteFile(file, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := invocation{}
	if err := cmd.parse(actionPreview, []string{"-f", file, "api", "--share", "--json"}); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	if err := cmd.share(t.Context(), sharing.Broker{}, "api", strings.NewReader(""), &output); err == nil {
		t.Fatal("publishing enabled")
	}
	var report previewReport
	if err := json.Unmarshal(
		output.Bytes(),
		&report,
	); err != nil || report.Actions.Share || report.Actions.Open || report.Verified || report.Outcome != "denied" ||
		report.Actions.ShareReason != "platform_unavailable" {
		t.Fatal(report, err)
	}
	if err := os.WriteFile(file, []byte("projects: {api: {image: nginx}}"), 0600); err != nil {
		t.Fatal(err)
	}
	output.Reset()
	cmd.sharePreview = false
	if err := cmd.preview("api", &output); err == nil {
		t.Fatal("removed link accepted")
	}
	if err := json.Unmarshal(
		output.Bytes(),
		&report,
	); err != nil || report.Outcome != "unavailable" || report.URL != "" ||
		report.Actions.Open {
		t.Fatal(report, err)
	}
	for _, flag := range []string{"--share", "--json", "--agent"} {
		if err := cmd.parse(actionPreview, []string{"api", "--open", flag}); err == nil {
			t.Fatal("browser launch accepted", flag)
		}
	}
	for _, answer := range []string{"n\n", "\n", "", "y"} {
		if err := confirmPreview(strings.NewReader(answer), &output); err == nil {
			t.Fatal("accepted cancellation")
		}
	}
}

func TestShare(t *testing.T) {
	file := filepath.Join(t.TempDir(), "bothy.yaml")
	if err := os.WriteFile(file, []byte("projects: {api: {image: nginx}}"), 0600); err != nil {
		t.Fatal(err)
	}
	offer := previewbroker.Offer{
		ID:        "private-comparison",
		URL:       "https://team.invalid",
		Owner:     "team",
		Audience:  "Members",
		Revision:  "abc",
		Target:    "team/api",
		ExpiresAt: time.Now().Add(time.Hour).UTC().Format(time.RFC3339),
	}
	published := 0
	broker := sharing.Broker{
		Available: func() bool { return true },
		Review:    func(context.Context, string, string) (previewbroker.Offer, error) { return offer, nil },
		Publish: func(_ context.Context, _, _ string, reviewed previewbroker.Offer) (previewbroker.Offer, error) {
			published++
			return reviewed, nil
		},
	}
	cmd := invocation{asJSON: true}
	cmd.opt.File = file
	var out bytes.Buffer
	if err := cmd.share(t.Context(), broker, "api", strings.NewReader("share api\n"), &out); err != nil {
		t.Fatal(err)
	}
	var report map[string]any
	if err := json.Unmarshal(
		out.Bytes(),
		&report,
	); err != nil || report["outcome"] != "review" || report["published"] != false || report["confirmationRequired"] != true || report["target"] != offer.Target || strings.Contains(out.String(), offer.ID) ||
		published != 0 {
		t.Fatal(out.String(), err)
	}
	cmd.asJSON = false
	if err := cmd.share(
		t.Context(),
		broker,
		"api",
		strings.NewReader("y\n"),
		&out,
	); !errors.Is(err, sharing.ErrCancelled) ||
		published != 0 {
		t.Fatal(err)
	}
	out.Reset()
	if err := cmd.share(
		t.Context(),
		broker,
		"api",
		strings.NewReader("share api\n"),
		&out,
	); err != nil || published != 1 ||
		!strings.Contains(out.String(), "Published "+offer.URL) {
		t.Fatal(err, out.String())
	}
}

package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPreview(t *testing.T) {
	now := time.Date(2027, 3, 4, 5, 6, 7, 0, time.UTC)
	p := Preview{
		URL:       "https://review.example.test:8443/shop/42",
		Revision:  "c36e7ae",
		Audience:  "Team VPN",
		ExpiresAt: "2027-03-04T06:06:07+01:00",
	}
	if err := p.validate(false); err != nil || !p.Expired(now) || p.Expired(now.Add(-time.Second)) {
		t.Fatal(p, err)
	}
	for _, link := range []string{"", "http://review.invalid", "https://", "https://wrong host", "https://user:secret@review.invalid", "https://a.invalid/?token=secret", "https://a.invalid#secret", "https://bad.invalid/%0a", "https://example.invalid:99999/", "https://example.invalid/../login", "https://-invalid/", "javascript:alert(1)"} {
		p.URL = link
		if err := p.validate(false); err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatal("invalid URL or diagnostic", err)
		}
	}
	for _, invalid := range []Preview{{ExpiresAt: "2026-01-01"}, {Audience: "one\ntwo"}, {Revision: "\x1b[31m"}} {
		invalid.URL = "https://preview.invalid"
		if invalid.validate(false) == nil {
			t.Fatal(invalid)
		}
	}
}

func TestPreviewOverride(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "bothy.yaml")
	local := filepath.Join(dir, "bothy.local.yaml")
	base := "projects: {api: {image: nginx, preview: {url: https://one.invalid, revision: abc123, audience: team}}}"
	if err := os.WriteFile(file, []byte(base), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(file, true); err == nil {
		t.Fatal("checkout accepted preview")
	}
	if err := os.WriteFile(local, []byte("projects: {api: {preview: {url: https://two.invalid}}}"), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Read(file, false)
	if err != nil || *cfg.Projects["api"].Preview != (Preview{URL: "https://two.invalid"}) {
		t.Fatal("mixed metadata", cfg, err)
	}
	if err := os.WriteFile(local, []byte("projects: {api: {preview: null}}"), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err = Read(file, false)
	if err != nil || cfg.Projects["api"].Preview != nil || cfg.Projects["api"].Image != "nginx" {
		t.Fatal("detach", cfg, err)
	}
	if err := os.WriteFile(local, []byte("jobs: {seed: {preview: {url: https://two.invalid}}}"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = Read(file, false); err == nil {
		t.Fatal("job accepted preview")
	}
}

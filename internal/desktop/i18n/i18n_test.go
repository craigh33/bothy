package i18n

import (
	"encoding/json"
	"regexp"
	"slices"
	"testing"
	"time"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/workspace"
)

func TestSetLanguage(t *testing.T) {
	t.Cleanup(func() { SetLanguage("en-GB") })
	for _, tc := range []struct{ choice, label, number, date string }{
		{"de-AT", "Bereit", "1.234,5", "29.12.2026 14:03:00"},
		{"en-GB", "Ready", "1,234.5", "29/12/2026 14:03:00"},
		{"es", "Ready", "1,234.5", "29/12/2026 14:03:00"},
		{"unknown", "Ready", "1,234.5", "29/12/2026 14:03:00"},
	} {
		t.Run(tc.choice, func(t *testing.T) {
			SetLanguage(tc.choice)
			at := time.Date(2026, time.December, 29, 14, 3, 0, 0, time.UTC)
			if T("Ready") != tc.label || T("%.1f", 1234.5) != tc.number || Time(at) != "14:03:00" ||
				DateTime(at) != tc.date {
				t.Fatal(T("Ready"), T("%.1f", 1234.5), Time(at), DateTime(at))
			}
		})
	}
}

func TestT(t *testing.T) {
	t.Cleanup(func() { SetLanguage("en-GB") })
	SetLanguage("de")
	if got := T("No catalogue entry"); got != "No catalogue entry" {
		t.Fatal(got)
	}
	for _, id := range []string{"Ready", "東京", "خدمة", "12%"} {
		if got := T("profile %s", id); got != "Profil "+id {
			t.Errorf("changed identifier %q in %q", id, got)
		}
	}
}

func TestN(t *testing.T) {
	t.Cleanup(func() { SetLanguage("en-GB") })
	SetLanguage("de")
	for count, want := range map[int]string{0: "0 Dienste", 1: "1 Dienst", 2: "2 Dienste", 1234: "1.234 Dienste"} {
		if got := N("%d service", "%d services", count); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func TestGermanCatalogue(t *testing.T) {
	entries := map[string]string{}
	if err := json.Unmarshal(german, &entries); err != nil {
		t.Fatal(err)
	}
	placeholders := regexp.MustCompile("%[-0-9.]*[dsf]")
	for k, v := range entries {
		if v == "" || !slices.Equal(placeholders.FindAllString(k, -1), placeholders.FindAllString(v, -1)) {
			t.Errorf("inconsistent translation %q = %q", k, v)
		}
	}
	w := workspace.Workspace{File: t.TempDir() + "/bothy.yaml"}
	w.State.Namespace = "demo"
	for _, tool := range app.Tools(w, "api") {
		keys := []string{tool.Title, tool.Description, tool.Confirm}
		for _, field := range tool.Fields {
			keys = append(keys, field.Label, field.Hint)
		}
		for _, key := range keys {
			if key != "" && entries[key] == "" {
				t.Errorf("%s missing %q", tool.ID, key)
			}
		}
	}
}

func TestWorkspacePhases(t *testing.T) {
	SetLanguage("de")
	t.Cleanup(func() { SetLanguage("en-GB") })
	for _, phase := range []string{"Not started", "starting", "running", "watching", "watch ended", "stopped", "failed"} {
		if T(phase) == phase {
			t.Errorf("untranslated phase %q", phase)
		}
	}
	if got := T("Saved · Refresh failed. %s", "Ready"); got != "Gespeichert · Aktualisierung fehlgeschlagen. Ready" {
		t.Fatal("changed raw error", got)
	}
}

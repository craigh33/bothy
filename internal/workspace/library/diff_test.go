package library

import (
	"slices"
	"testing"
)

func TestDiff(t *testing.T) {
	original := Choices{
		Profile:  "web",
		Services: map[string]bool{"web": false},
		Sources:  map[string]string{"api": "local"},
	}
	changed := original.WithLocal(map[string]bool{"web": true, "api": false}, map[string]string{"api": "published"})
	changed.Profile = ""
	want := []Change{
		{"profile", "web", ""},
		{"services.api", "", "false"},
		{"services.web", "false", "true"},
		{"sources.api", "local", "published"},
	}
	if got := original.Diff(changed); !slices.Equal(got, want) {
		t.Fatal(got)
	}
	if got := changed.Diff(changed); len(got) != 0 {
		t.Fatal(got)
	}
}

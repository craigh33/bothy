package main

import (
	"strings"
	"testing"
)

func TestSelectWorkspace(t *testing.T) {
	states := []state{{Name: "shop", Namespace: "bothy-aaaaaaaaaaaa", Path: "a"}, {Name: "shop", Namespace: "bothy-bbbbbbbbbbbb", Path: "b"}, {Name: "tools", Namespace: "bothy-cccccccccccc", Path: "c"}, {Name: "shop", Environment: "review", Namespace: "bothy-dddddddddddd", Path: "d"}, {Name: "unused"}}
	for selector, want := range map[string]string{"aaaaaaaaaaaa": "a", "bbbbbbbbbbbb": "b", "tools": "c", "tools@default": "c", "shop@review": "d", "dddddddddddd": "d"} {
		got, err := selectWorkspace(states, selector)
		if err != nil || got.Path != want {
			t.Fatalf("%s: got %q, %v", selector, got.Path, err)
		}
	}
	for selector, want := range map[string]string{"shop": "ambiguous", "unused": "unknown", "missing": "unknown"} {
		if _, err := selectWorkspace(states, selector); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("%s: %v", selector, err)
		}
	}
}

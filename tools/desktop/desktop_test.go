package main

import (
	"strings"
	"testing"
)

func TestRun(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, tag := range []string{"", "v0.0.0", "dev", "v1", "1.2.3", "v1.2.3-pre.1", "v1.2.3+build", "v1.2.3/../bad"} {
		if err := run(t.Context(), "cask", tag); err == nil || !strings.Contains(err.Error(), "VERSION") {
			t.Errorf("%q: expected invalid release version, got %v", tag, err)
		}
	}
}

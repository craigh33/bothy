package watch

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPoll(t *testing.T) {
	file := filepath.Join(t.TempDir(), "optional.yaml")
	files := New(file)
	original := files.Digest()
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if files.Current() || files.Poll() || files.Digest() != original {
		t.Fatal("first sample must invalidate review without accepting a change")
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if files.Poll() || files.Poll() || !files.Current() || files.Digest() != original {
		t.Fatal("a reverted edit must not trigger reload")
	}
	if err := os.WriteFile(file, []byte("projects: {}"), 0600); err != nil {
		t.Fatal(err)
	}
	if files.Poll() || !files.Poll() || !files.Current() || files.Digest() == original || files.Poll() {
		t.Fatal("stable contents must replace the previous review once")
	}
}

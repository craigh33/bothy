package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/workspace"
)

func TestTransition(t *testing.T) {
	change := workspace.Transition{Action: workspace.Develop, Launch: &workspace.LaunchOptions{}}
	client := Client{Binary: "bothy"}
	if err := client.Transition(change); err == nil || !strings.Contains(err.Error(), "absolute path") {
		t.Fatal(err)
	}
	client.Binary = filepath.Join(t.TempDir(), "missing")
	if err := client.Transition(change); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
}

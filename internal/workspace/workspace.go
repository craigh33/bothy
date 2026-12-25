// Package workspace owns workspace identity, persistent state, launches and port forwards.
package workspace

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/craigh33/bothy/internal/helm"
	"github.com/craigh33/bothy/internal/stack"
	"github.com/craigh33/bothy/internal/store"
)

// Binding records the requested port, actual listener and owning forward process.
type Binding struct {
	Service    string `json:"service,omitempty"`
	Local      int    `json:"local"`
	Requested  int    `json:"requested"`
	PID        int    `json:"pid,omitempty"`
	Advertised bool   `json:"advertised,omitempty"`
}

// State is the on-disk workspace record shared by CLI commands and the dashboard.
type State struct {
	Releases    map[string]helm.Release `json:"releases,omitempty"`
	Environment string                  `json:"environment,omitempty"`
	HTTP        map[string]int          `json:"http,omitempty"`
	Name        string                  `json:"name"`
	Path        string                  `json:"path"`
	Namespace   string                  `json:"namespace"`
	Runtime     string                  `json:"runtime"`
	Cluster     string                  `json:"cluster"`
	Phase       string                  `json:"phase"`
	Ports       map[string]Binding      `json:"ports"`
	Projects    []string                `json:"projects"`
	Builds      []string                `json:"builds"`
	Selected    []string                `json:"selected"`
	Addons      []string                `json:"addons,omitempty"`
	Sources     map[string]string       `json:"sources"`
}

func (s State) String() string {
	if s.Environment == "" {
		return s.Name
	}
	return s.Name + "@" + s.Environment
}

// Workspace holds one launch and the state it shares with later commands.
type Workspace struct {
	stack.Stack

	Home, File, DataDir, StatePath string
	State                          State
	ports                          map[string]Binding
	reserved                       map[int]bool
}

// List reads the state records under the given Bothy home.
func List(home string) ([]State, error) {
	files, err := filepath.Glob(filepath.Join(home, "stacks", "*", "state.json"))
	if err != nil {
		return nil, err
	}
	var list []State
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		var st State
		if err = json.Unmarshal(data, &st); err != nil {
			return nil, err
		}
		list = append(list, st)
	}
	return list, nil
}

// Select finds one workspace by ID or project and environment name.
func Select(states []State, selector string) (State, error) {
	var selected State
	selector = strings.TrimSuffix(selector, "@default")
	for _, s := range states {
		if s.Namespace == "" {
			continue
		}
		if s.String() == selector || strings.TrimPrefix(s.Namespace, "bothy-") == selector {
			if selected.Path != "" {
				return State{}, fmt.Errorf("ambiguous workspace %q, use an ID from bothy list", selector)
			}
			selected = s
		}
	}
	if selected.Path == "" {
		return State{}, fmt.Errorf("unknown workspace %q, run bothy list", selector)
	}
	return selected, nil
}

// Open loads the saved state, taking the launch lock before reading for a mutating command.
// The caller must close a non-nil lock when the command finishes.
func (w *Workspace) Open(environment, namespace string, exclusive bool) (*os.File, error) {
	identity := w.File
	if environment != "" {
		identity += "\x00" + environment
	}
	w.Owner = fmt.Sprintf("%x", sha256.Sum256([]byte(identity)))[:12]
	w.Namespace = "bothy-" + w.Owner
	if namespace != "" && namespace != w.Namespace {
		return nil, errors.New("workspace identity changed, run bothy list")
	}
	w.DataDir = filepath.Join(w.Home, "stacks", w.Owner)
	if err := os.MkdirAll(w.DataDir, 0700); err != nil {
		return nil, err
	}
	var lock *os.File
	var err error
	if exclusive {
		lock, err = store.Lock(filepath.Join(w.DataDir, "launch.lock"), true)
		if err != nil {
			return nil, fmt.Errorf("stop the current launch or watch first: %w", err)
		}
	}
	w.StatePath = filepath.Join(w.DataDir, "state.json")
	w.State = State{}
	data, err := os.ReadFile(w.StatePath)
	if err == nil {
		err = json.Unmarshal(data, &w.State)
	} else if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	if err != nil {
		if lock != nil {
			err = errors.Join(err, lock.Close())
		}
		return nil, err
	}
	w.State.Environment = environment
	return lock, nil
}

// Home creates the private state directory and returns its canonical path.
func Home() (string, error) {
	home := os.Getenv("BOTHY_HOME")
	if home == "" {
		dir, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		home = filepath.Join(dir, ".local/share/bothy")
	}
	home, err := filepath.Abs(home)
	if err != nil {
		return "", err
	}
	// #nosec G703 -- BOTHY_HOME selects the state root itself. Abs has normalized the user-selected directory.
	if err = os.MkdirAll(home, 0700); err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(home)
}

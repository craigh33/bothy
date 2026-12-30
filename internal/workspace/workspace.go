// Package workspace owns workspace identity, persistent state, launches and port forwards.
package workspace

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/deploy/compose"
	"github.com/craigh33/bothy/internal/deploy/helm"
	"github.com/craigh33/bothy/internal/deploy/stack"
	"github.com/craigh33/bothy/internal/host/store"
	"github.com/craigh33/bothy/internal/project/checkout"
	"github.com/craigh33/bothy/internal/project/config"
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
	Compose          *compose.Instance        `json:"compose,omitempty"`
	Attempt          cluster.Attempt          `json:"attempt,omitzero"`
	ConnectionChecks map[string]string        `json:"connectionChecks,omitempty"`
	External         config.ExternalWorkloads `json:"external,omitempty"`
	ApprovalID       string                   `json:"approvalID,omitempty"`
	// ReviewID is transient. A client captures it when displaying a confirmation.
	ReviewID string `json:"-"`

	CheckoutID     string `json:"checkoutID,omitempty"`
	CleanupPending bool   `json:"cleanupPending,omitempty"`
	Kubeconfig     string `json:"kubeconfig,omitempty"`
	ClusterID      string `json:"clusterID,omitempty"`

	Profile     string   `json:"profile,omitempty"`
	DevServices []string `json:"devServices,omitempty"`
	Published   bool     `json:"published,omitempty"`
	WatchConfig bool     `json:"watchConfig,omitempty"`
	WatchID     string   `json:"watchID,omitempty"`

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
	Provider                       string
	State                          State
	// WatchReady runs once when Skaffold dev starts. It does not indicate service health.
	WatchReady func()
	// Approval rechecks opt-in agent access before local side effects.
	Approval   func() error
	ApprovalID string

	defaults            defaults
	defaultsErr         error
	reviewed            *configWatch
	selection           launchSelection
	ports               map[string]Binding
	reserved            map[int]bool
	unknownReservations bool
}

// Inventory contains readable records and the errors that prevent proving alias or port ownership.
type Inventory struct {
	States     []State
	Unreadable error
}

// List keeps per-workspace failures separate from a failure to enumerate the state directory.
func List(home string) (Inventory, error) {
	root := filepath.Join(home, "stacks")
	dirs, err := os.ReadDir(root)
	if errors.Is(err, os.ErrNotExist) {
		return Inventory{}, nil
	}
	if err != nil {
		return Inventory{}, err
	}
	var list Inventory
	var skipped []error
	for _, dir := range dirs {
		if !dir.IsDir() && dir.Type()&os.ModeSymlink == 0 {
			continue
		}
		state, err := readState(filepath.Join(root, dir.Name(), "state.json"), dir.Name())
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			skipped = append(skipped, err)
			continue
		}
		list.States = append(list.States, state)
	}
	list.Unreadable = errors.Join(skipped...)
	return list, nil
}

func readState(path, owner string) (State, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return State{}, fmt.Errorf("check workspace file permissions: %w", err)
	}
	var state *State
	if err = json.Unmarshal(data, &state); err != nil {
		return State{}, fmt.Errorf("restore workspace file %s from backup: %w", path, err)
	}
	if state == nil || (state.active() || state.Namespace != "") && state.Namespace != "bothy-"+owner {
		return State{}, fmt.Errorf("invalid workspace identity in %s, restore it from backup", path)
	}
	if !state.validCompose() {
		return State{}, errors.New("invalid Compose workspace identity")
	}
	if !state.validAttempt(owner) {
		return State{}, errors.New("invalid saved runner attempt")
	}
	for _, p := range cluster.Providers() {
		if p.Name != state.Runtime || p.Managed {
			continue
		}
		if state.Cluster == "" || state.ClusterID == "" || state.Kubeconfig == "" {
			return State{}, fmt.Errorf("missing saved Kubernetes target in %s", path)
		}
		for _, f := range filepath.SplitList(state.Kubeconfig) {
			if !filepath.IsAbs(f) {
				return State{}, fmt.Errorf("invalid kubeconfig path in %s", path)
			}
		}
	}
	return *state, nil
}

func (s State) validAttempt(owner string) bool {
	if s.Attempt == (cluster.Attempt{}) {
		return true
	}
	env, err := s.Attempt.Environment()
	return err == nil && s.Attempt.Valid() && s.Environment == env && s.Runtime == cluster.Existing &&
		s.Namespace == "bothy-"+owner && s.CheckoutID != "" && ID(s.Path, env) == owner
}

// Select finds one workspace by ID, or by name and environment when all records are readable.
func (list Inventory) Select(selector string) (State, error) {
	var selected State
	selector = strings.TrimSuffix(selector, "@default")
	for _, s := range list.States {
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
	if list.Unreadable != nil && selected.Namespace != "bothy-"+selector {
		return State{}, fmt.Errorf(
			"cannot verify workspace %q, use an ID from bothy list: %w",
			selector,
			list.Unreadable,
		)
	}
	if selected.Path == "" {
		return State{}, fmt.Errorf("unknown workspace %q, run bothy list", selector)
	}
	return selected, nil
}

// ID identifies the canonical configuration path and environment.
func ID(file, environment string) string {
	if environment != "" {
		file += "\x00" + environment
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(file)))[:12]
}

// CheckCheckout guards retained resources when a new checkout replaces an old
// one at the same path. Editors can replace the config file on an ordinary save.
func (w *Workspace) CheckCheckout() error {
	identity, err := checkout.Identity(w.File)
	if err != nil {
		return fmt.Errorf("identify checkout for %s: %w", w.File, err)
	}
	current := ID(w.File, identity)
	if w.State.CheckoutID != "" && w.State.CheckoutID != current {
		return fmt.Errorf(
			"workspace %s has retained data from another checkout at this path, use a new environment with -e or restore the original directory",
			w.Owner,
		)
	}
	w.CheckoutID = current
	return nil
}

const defaultChoice = "default"

// Environment normalizes the default environment and disallows names that look like IDs.
func Environment(name string) (string, error) {
	if name == "" || name == defaultChoice {
		return "", nil
	}
	if !config.Slug.MatchString(name) || regexp.MustCompile("^[a-f0-9]{12}$").MatchString(name) {
		return "", errors.New(
			"choose an environment name up to 40 characters starting with a lowercase letter, using lowercase letters, digits and hyphens, distinct from a workspace ID",
		)
	}
	return name, nil
}

func (w *Workspace) identify(environment, namespace string) error {
	w.Owner = ID(w.File, environment)
	w.Namespace = "bothy-" + w.Owner
	if namespace != "" && namespace != w.Namespace {
		return errors.New("workspace identity changed, run bothy list")
	}
	w.DataDir = filepath.Join(w.Home, "stacks", w.Owner)
	w.StatePath = filepath.Join(w.DataDir, "state.json")
	return nil
}

// Inspect reads a workspace without creating its directory or lock.
func (w *Workspace) Inspect(environment, namespace string) error {
	if err := w.identify(environment, namespace); err != nil {
		return err
	}
	if err := w.read(environment); err != nil {
		return errors.New("cannot read saved workspace state, check bothy list --offline")
	}
	if err := w.CheckCheckout(); err != nil {
		return errors.New(
			"cannot verify retained data for this checkout, restore the original directory or choose a new environment",
		)
	}
	return nil
}

// CheckApproval revalidates the confirmed inputs and any agent grant before another step.
func (w *Workspace) CheckApproval() error {
	if w.reviewed != nil && !w.reviewed.files.Current() {
		return errReviewChanged
	}
	if w.Attempt.NamespaceUID != "" {
		return w.CheckAttempt()
	}
	if w.Approval != nil {
		return w.Approval()
	}
	return nil
}

// Open loads the saved state, taking the launch lock before reading for a mutating command.
// The caller must close a non-nil lock when the command finishes.
func (w *Workspace) Open(environment, namespace string, exclusive bool) (*os.File, error) {
	if err := w.identify(environment, namespace); err != nil {
		return nil, err
	}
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
	if err = w.read(environment); err != nil {
		if lock != nil {
			err = errors.Join(err, lock.Close())
		}
		return nil, err
	}
	return lock, nil
}

func (w *Workspace) read(environment string) error {
	state, err := readState(w.StatePath, w.Owner)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	w.State = state
	w.State.Environment = environment
	// A damaged preset must never prevent stopping a workspace.
	w.defaults, w.defaultsErr = w.readDefaults()
	return nil
}

// HomePath locates the state directory without creating it.
func HomePath() (string, error) {
	home := os.Getenv("BOTHY_HOME")
	if home == "" {
		dir, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		home = filepath.Join(dir, ".local/share/bothy")
	}
	return filepath.Abs(home)
}

// Home creates the private state directory and returns its canonical path.
func Home() (string, error) {
	home, err := HomePath()
	if err != nil {
		return "", err
	}
	// #nosec G703 -- BOTHY_HOME selects the state root itself. Abs has normalized the user-selected directory.
	if err = os.MkdirAll(home, 0700); err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(home)
}

func (s State) validCompose() bool {
	if s.Compose == nil {
		return s.Runtime != compose.Runtime
	}
	return s.Runtime == compose.Runtime && s.Namespace != "" && s.Compose.Project == s.Namespace &&
		s.Compose.Owner != ""
}

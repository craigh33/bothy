// Package library combines local project history with saved workspace records.
package library

import (
	"cmp"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"

	"github.com/craigh33/bothy/internal/workspace"
)

// Preferences stores recent projects independently from workspace settings.
type Preferences interface {
	String(string) string
	SetString(string, string)
	RemoveValue(string)
}

// Project identifies a checkout and environment without retaining runtime data.
type Project struct {
	Path        string `json:"path"`
	Environment string `json:"environment"`
	Name        string `json:"name"`
}

// Library keeps the most recently opened projects first, scoped to a Bothy home.
type Library struct {
	Home   string
	recent []Project
	prefs  Preferences
	key    string
}

// New restores local history without opening a project or contacting a cluster.
func New(home string, prefs Preferences) *Library {
	l := &Library{Home: home, key: "desktop.recent." + home, prefs: prefs}
	var recent []Project
	if err := json.Unmarshal([]byte(prefs.String(l.key)), &recent); err == nil {
		for _, p := range recent {
			if filepath.IsAbs(p.Path) && p.Name != "" {
				l.recent = append(l.recent, p)
			}
		}
	}
	return l
}

// Remember records a successfully opened workspace, including unlaunched files.
func (l *Library) Remember(w workspace.Workspace) {
	p := Project{Path: w.File, Environment: w.State.Environment, Name: w.State.Name}
	if len(l.recent) > 0 && l.recent[0] == p {
		return
	}
	l.recent = slices.DeleteFunc(
		l.recent,
		func(other Project) bool { return p.Path == other.Path && p.Environment == other.Environment },
	)
	const limit = 12
	l.recent = append([]Project{p}, l.recent[:min(len(l.recent), limit-1)]...)
	if data, err := json.Marshal(l.recent); err == nil {
		l.prefs.SetString(l.key, string(data))
	}
}

// Last returns the project to resume, or an empty project on first launch.
func (l *Library) Last() Project {
	if len(l.recent) == 0 {
		return Project{}
	}
	return l.recent[0]
}

// Clear forgets only local history. Launched workspaces remain in the inventory.
func (l *Library) Clear() {
	l.recent = nil
	l.prefs.RemoveValue(l.key)
}

// Scope determines which local records are visible.
type Scope int

const (
	All Scope = iota
	Recent
	Saved
)

// Entries returns matching projects, preferring verified inventory metadata.
func (l *Library) Entries(saved []workspace.State, query string) []workspace.State {
	return l.Filter(saved, All, query)
}

// Filter preserves recency for recent projects and inventory order for saved workspaces.
func (l *Library) Filter(saved []workspace.State, scope Scope, query string) []workspace.State {
	entries := make([]workspace.State, 0, len(saved)+len(l.recent))
	type identity struct{ file, env string }
	available := make(map[identity]workspace.State, len(saved))
	for _, s := range saved {
		available[identity{s.Path, s.Environment}] = s
	}
	if scope != Saved {
		for _, p := range l.recent {
			key := identity{p.Path, p.Environment}
			s, ok := available[key]
			if !ok {
				s = workspace.State{Path: p.Path, Environment: p.Environment, Name: p.Name}
			}
			entries = append(entries, s)
			delete(available, key)
		}
	}
	if scope != Recent {
		for _, s := range saved {
			if _, ok := available[identity{s.Path, s.Environment}]; ok {
				entries = append(entries, s)
			}
		}
	}
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return entries
	}
	return slices.DeleteFunc(entries, func(s workspace.State) bool {
		fields := []string{
			s.String(), s.Cluster, s.Runtime, s.Path, Runtime(s.Runtime),
			cmp.Or(s.Environment, "default"), cmp.Or(s.Phase, "Not started"),
		}
		return !strings.Contains(strings.ToLower(strings.Join(fields, " ")), q)
	})
}

// Runtime formats a saved provider without inferring one for unlaunched files.
func Runtime(name string) string {
	switch name {
	case "kind":
		return "Kind"
	case "orbstack":
		return "OrbStack"
	case "docker-desktop":
		return "Docker Desktop"
	case "apple":
		return "Apple Container"
	case "minikube":
		return "Minikube"
	case "compose":
		return "Compose"
	case "":
		return "—"
	default:
		return name
	}
}

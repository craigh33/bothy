package infrastructure

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/craigh33/bothy/internal/host/store"
)

// Binding retains only the declared handoff and the mapping it was reviewed against.
type Binding struct {
	Environment

	Mappings map[string]Mapping `json:"mappings"`
}

type History struct {
	Current  *Binding `json:"current"`
	Previous *Binding `json:"previous,omitempty"`
}

// Path is private to this project configuration, shared across its local launches.
func Path(file string) string {
	dir := filepath.Dir(file)
	stem := strings.TrimSuffix(filepath.Base(file), filepath.Ext(file))
	if filepath.Base(dir) != ".bothy" {
		dir = filepath.Join(dir, ".bothy")
		stem += ".root"
	}
	return filepath.Join(dir, stem+".infra.local.json")
}

func Load(file string) (History, store.Document, error) {
	var h History
	path := Path(file)
	for _, name := range []string{filepath.Dir(path), path} {
		info, err := os.Lstat(name)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil || info.Mode()&os.ModeSymlink != 0 ||
			name == path && (!info.Mode().IsRegular() || info.Size() > 8*maxExport) {
			return h, store.Document{}, errors.New("invalid local infrastructure file or directory")
		}
	}
	doc, err := store.ReadDocument(path)
	if err != nil {
		return h, doc, err
	}
	if data := doc.Bytes(); data != nil {
		if json.Unmarshal(data, &h) != nil || !bytes.Equal(data, h.Bytes()) {
			return History{}, doc, errors.New(
				"generated infrastructure file changed, move it aside and review a fresh import",
			)
		}
	}
	return h, doc, nil
}

// Bytes uses a deterministic encoding to detect edits outside the review flow.
func (h History) Bytes() []byte {
	data, _ := json.Marshal(h)
	record := struct {
		History

		Digest string `json:"digest"`
	}{h, fmt.Sprintf("%x", sha256.Sum256(data))}
	out, _ := json.MarshalIndent(record, "", "  ")
	return append(out, '\n')
}

// Change excludes resource values, endpoints and secret references.
type Change struct {
	Type      string   `json:"type"`
	Fields    []string `json:"fields,omitempty"`
	Resource  string   `json:"resource"`
	Action    string   `json:"action"`
	Mode      string   `json:"mode"`
	Consumers []string `json:"consumers,omitempty"`
}

type Review struct {
	Source           Source   `json:"source"`
	Environment      string   `json:"environment"`
	PreviousRevision string   `json:"previousRevision,omitempty"`
	Changes          []Change `json:"changes"`
	ReviewID         string   `json:"reviewID,omitempty"`
	Applied          bool     `json:"applied"`
}

func (h History) Diff() Review {
	r := Review{Source: h.Current.Source, Environment: h.Current.Environment.Environment, Changes: []Change{}}
	old := h.Previous
	if old == nil {
		old = &Binding{}
	}
	r.PreviousRevision = old.Source.Revision
	all := maps.Clone(h.Current.Resources)
	maps.Copy(all, old.Resources)
	for _, key := range slices.Sorted(maps.Keys(all)) {
		before, was := old.Resources[key]
		after, now := h.Current.Resources[key]
		change := Change{Type: after.Type, Resource: key, Mode: h.Current.Mappings[key].Mode}
		switch {
		case !was:
			change.Action = "add"
		case !now:
			change.Action = "remove"
			change.Type = before.Type
			change.Mode = old.Mappings[key].Mode
		case before != after || old.Mappings[key] != h.Current.Mappings[key]:
			change.Action = "change"
			for field, different := range map[string]bool{
				"type":        before.Type != after.Type,
				"name":        before.Name != after.Name,
				"topic":       before.Topic != after.Topic,
				"queue":       before.Queue != after.Queue,
				"secretRef":   before.SecretRef != after.SecretRef,
				"url":         before.URL != after.URL,
				"artifactRef": before.ArtifactRef != after.ArtifactRef,
				"mapping":     old.Mappings[key] != h.Current.Mappings[key],
			} {
				if different {
					change.Fields = append(change.Fields, field)
				}
			}
			slices.Sort(change.Fields)
		default:
			continue
		}
		r.Changes = append(r.Changes, change)
	}
	return r
}

// Next builds the candidate without altering either the export or the project.
func (h History) Next(project string, p *Policy, file string) (History, error) {
	if file == "" {
		if h.Previous == nil {
			return History{}, errors.New("no previous infrastructure import")
		}
		h.Current, h.Previous = h.Previous, h.Current
		if !maps.Equal(h.Current.Mappings, p.Resources) {
			return History{}, errors.New("previous infrastructure mappings no longer match")
		}
		return h, p.Check(project, &h.Current.Environment)
	}
	e, err := Read(file)
	if err != nil {
		return History{}, err
	}
	if err = p.Check(project, &e); err != nil {
		return History{}, err
	}
	for _, old := range []*Binding{h.Current, h.Previous} {
		if old != nil && old.Environment.Environment == e.Environment && old.Project == e.Project &&
			old.Source.Revision == e.Source.Revision &&
			old.Source.Stack == e.Source.Stack &&
			old.Source.Tool == e.Source.Tool &&
			!reflect.DeepEqual(old.Environment, e) {
			return History{}, errors.New("different infrastructure export reused the same revision")
		}
	}
	return History{Current: &Binding{Environment: e, Mappings: p.Resources}, Previous: h.Current}, nil
}

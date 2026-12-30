package workspace

import (
	"cmp"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/craigh33/bothy/internal/host/store"
	"github.com/craigh33/bothy/internal/project/config"
	"github.com/craigh33/bothy/internal/workspace/library"
)

const (
	ExportSettings = "export"
	ImportSettings = "import"
	UndoSettings   = "undo"
)

// SettingsRequest selects a named preset for one explicit checkout and environment.
type SettingsRequest struct {
	Action, Name, Library, Profile string
}

// SettingsReview contains the allowlisted diff presented by every client.
type SettingsReview struct {
	SchemaVersion int              `json:"schemaVersion"`
	Action        string           `json:"action"`
	Name          string           `json:"name,omitempty"`
	Project       library.Project  `json:"project"`
	Changes       []library.Change `json:"changes"`
	Kept          []library.Change `json:"kept,omitempty"`
	ReviewID      string           `json:"reviewId"`
	Applied       bool             `json:"applied"`

	library *library.File
	next    library.Choices
}

var errStaleSettings = errors.New("settings changed since review, preview the changes again")

// Settings inspects files offline. A nonempty review ID authorizes exactly the
// changes shown by a previous call. No runtime or permissions are transferred.
func (w *Workspace) Settings(request SettingsRequest, reviewID string) (SettingsReview, error) {
	snapshot := *w
	result, err := snapshot.reviewSettings(request)
	if err != nil || reviewID == "" {
		return result, err
	}
	if reviewID != result.ReviewID {
		return SettingsReview{}, errStaleSettings
	}
	if len(result.Changes) == 0 {
		return result, nil
	}

	err = snapshot.commitSettings(request, &result)
	result.Applied = err == nil
	return result, err
}

func (w *Workspace) commitSettings(request SettingsRequest, result *SettingsReview) (err error) {
	launch, err := w.Open(w.State.Environment, w.Namespace, true)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, launch.Close()) }()
	switches, err := store.Lock(filepath.Join(w.DataDir, "services.lock"), true)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, switches.Close()) }()

	checked, err := w.reviewSettings(request)
	if err != nil {
		return err
	}
	if checked.ReviewID != result.ReviewID {
		return errStaleSettings
	}
	if request.Action == ExportSettings {
		err = checked.library.Save(request.Name, library.Preset{Project: result.Project, Choices: result.next})
	} else {
		d := defaults{Version: 1, Current: result.next, Previous: w.defaults.Current}
		err = store.Save(filepath.Join(w.DataDir, defaultsFile), d)
	}
	return err
}

func (w *Workspace) reviewSettings(req SettingsRequest) (SettingsReview, error) {
	var review SettingsReview
	env, err := Environment(w.State.Environment)
	if err != nil {
		return review, err
	}
	file, err := filepath.EvalSymlinks(w.File)
	if err != nil || !filepath.IsAbs(file) || file != w.File || !filepath.IsAbs(w.Home) {
		return review, errors.New("reopen the project checkout")
	}
	if err = w.Inspect(env, w.Namespace); err != nil {
		return review, err
	}
	if w.defaultsErr != nil {
		return review, w.defaultsErr
	}
	if w.State.Attempt.ID != "" {
		return review, errors.New("runner settings cannot be shared")
	}
	project, err := library.Identify(file, cmp.Or(env, defaultChoice))
	if err != nil {
		return review, err
	}
	switches, err := w.ServiceOverrides()
	if err != nil {
		return review, errors.New("cannot read saved switches")
	}
	review = SettingsReview{SchemaVersion: 1, Action: req.Action, Name: req.Name, Project: project}
	before := w.defaults.Current
	local := before.WithLocal(switches, w.State.Sources)
	if !local.Valid() {
		return SettingsReview{}, errors.New("invalid saved source or service choice")
	}
	if err = review.selectChoices(req, w, local); err != nil {
		return SettingsReview{}, err
	}
	effective := review.next.WithLocal(switches, w.State.Sources)
	if err = w.validateChoices(review.next, effective); err != nil {
		return SettingsReview{}, err
	}
	if req.Action != ExportSettings {
		review.Changes = before.Diff(review.next)
		review.Kept = review.next.Diff(effective)
	}
	revision := ""
	if review.library != nil {
		revision = review.library.Revision()
	}
	data, err := json.Marshal([]any{review, req, w.Home, w.Owner, w.CheckoutID, w.ReviewID(), revision})
	if err != nil {
		return SettingsReview{}, err
	}
	review.ReviewID = fmt.Sprintf("%x", sha256.Sum256(data))
	return review, nil
}

func (r *SettingsReview) selectChoices(req SettingsRequest, w *Workspace, local library.Choices) error {
	if req.Action == UndoSettings {
		if w.defaults.Version == 0 {
			return errors.New("no previous import to restore")
		}
		r.next = w.defaults.Previous
		return nil
	}
	if !config.Slug.MatchString(req.Name) {
		return errors.New("choose a short lowercase preset name")
	}
	lib, err := library.Read(req.Library)
	if err != nil {
		return err
	}
	r.library = lib
	entry, exists := lib.Lookup(req.Name)
	if exists && entry.Project != r.Project {
		return errors.New("preset belongs to a different repository, config file or environment")
	}
	switch req.Action {
	case ExportSettings:
		local.Profile = cmp.Or(req.Profile, w.Profile())
		r.next = local
		r.Changes = entry.Choices.Diff(local)
		if !exists {
			r.Changes = append([]library.Change{{Field: "preset", After: req.Name}}, r.Changes...)
		}
	case ImportSettings:
		if !exists {
			return errors.New("unknown preset in this workspace library")
		}
		r.next = entry.Choices
	default:
		return errors.New("unknown workspace settings operation")
	}
	return nil
}

func (w *Workspace) validateChoices(next, effective library.Choices) error {
	cfg, err := config.Read(w.File, false)
	if err != nil || w.validateOwnership(cfg) != nil {
		return errors.New("check project configuration and ownership")
	}
	if !next.Valid() || next.Profile != "" && cfg.Profiles[next.Profile] == nil {
		return errors.New("invalid or missing profile")
	}
	for name := range effective.Services {
		if cfg.Projects[name] == nil {
			return fmt.Errorf("unknown managed service %s", name)
		}
	}
	if err := next.CheckSources(&cfg); err != nil {
		return err
	}
	if err := effective.CheckSources(&cfg); err != nil {
		return err
	}
	opt := config.Options{File: w.File, Profile: next.Profile, Sources: effective.Sources, Enabled: effective.Services}
	if cfg.Resolve(opt) != nil {
		return errors.New("cannot resolve the selected projects, check sources and connections")
	}
	for _, project := range cfg.Projects {
		if *project.Deploy {
			return nil
		}
	}
	return errors.New("keep at least one project enabled")
}

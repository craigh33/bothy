package workspace

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/craigh33/bothy/internal/project/config"
	"github.com/craigh33/bothy/internal/workspace/library"
)

const defaultsFile = "settings.json"

// Imported defaults and one rollback point share a single atomic write.
// Local service overrides and launch records remain independently editable.
type defaults struct {
	Version  int             `json:"version"`
	Current  library.Choices `json:"current"`
	Previous library.Choices `json:"previous"`
}

func (w *Workspace) readDefaults() (defaults, error) {
	var d defaults
	data, err := os.ReadFile(filepath.Join(w.DataDir, defaultsFile))
	if errors.Is(err, os.ErrNotExist) {
		return d, nil
	}
	if err != nil {
		return d, err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if dec.Decode(&d) != nil || !errors.Is(dec.Decode(&struct{}{}), io.EOF) || d.Version != 1 || !d.Current.Valid() ||
		!d.Previous.Valid() {
		return defaults{}, errors.New("invalid imported workspace settings, restore a version 1 record")
	}
	return d, nil
}

// Profile returns the running profile or the default for a new launch.
func (w *Workspace) Profile() string {
	if w.defaults.Version != 0 && !w.State.active() {
		return w.defaults.Current.Profile
	}
	return w.State.Profile
}

func (w *Workspace) applyDefaults(opt *config.Options) error {
	if w.defaultsErr != nil {
		return w.defaultsErr
	}
	d := w.defaults.Current
	opt.Profile = cmp.Or(opt.Profile, d.Profile)
	opt.File = w.File
	choices := d.WithLocal(opt.Enabled, w.State.Sources)
	opt.Enabled, opt.Sources = choices.Services, choices.Sources
	return nil
}

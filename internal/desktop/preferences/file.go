// Package preferences reads and updates the portable Bothy desktop dotfile.
package preferences

import (
	"bytes"
	"errors"
	"fmt"
	"io"

	"go.yaml.in/yaml/v3"

	"github.com/craigh33/bothy/internal/desktop/viewmodel/settings"
	"github.com/craigh33/bothy/internal/host/store"
)

// File retains the source reviewed by the user, including a symlink's target.
type File struct {
	values   settings.Appearance
	document store.Document
}

// Open reads display settings without creating any files or directories.
func Open() (File, error) {
	path, err := store.ConfigPath("desktop.yaml")
	if err != nil {
		return File{}, err
	}
	doc, err := store.ReadDocument(path)
	if err != nil {
		return File{}, err
	}
	data := doc.Bytes()
	values := settings.Appearance{}.Validated()
	if data != nil {
		if err := decode(data, &values); err != nil {
			return File{}, fmt.Errorf("read %s: %w", path, err)
		}
	}
	return File{values: values, document: doc}, nil
}

// Values returns a copy that can be edited before saving.
func (f *File) Values() settings.Appearance { return f.values }

func decode(data []byte, values *settings.Appearance) error {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(values); err != nil {
		return err
	}
	if err := dec.Decode(new(yaml.Node)); !errors.Is(err, io.EOF) {
		return errors.New("expected one YAML document")
	}
	// YAML decoding into Go values silently accepts nulls and truncates floats.
	var fields map[string]any
	if err := yaml.Unmarshal(data, &fields); err != nil || fields == nil {
		return errors.New("expected a settings mapping")
	}
	for key, value := range fields {
		switch value.(type) {
		case string, int:
		default:
			return fmt.Errorf("invalid value for %s", key)
		}
	}
	if *values != values.Validated() {
		return errors.New("unsupported mode, theme, language or size")
	}
	return nil
}

// Save writes validated appearance preferences after checking for edits.
func (f *File) Save(next settings.Appearance) error {
	if f.document.Path() == "" || next != next.Validated() {
		return errors.New("invalid desktop settings")
	}
	if next == f.values {
		return nil
	}
	data, err := yaml.Marshal(next)
	if err != nil {
		return err
	}
	if err = f.document.Save(data); err != nil {
		return err
	}
	f.values = next
	return nil
}

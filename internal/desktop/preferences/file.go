// Package preferences reads and updates the portable Bothy desktop dotfile.
package preferences

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"

	"go.yaml.in/yaml/v3"

	"github.com/craigh33/bothy/internal/desktop/viewmodel/settings"
)

// File retains the source reviewed by the user, including a symlink's target.
type File struct {
	values       settings.Appearance
	path, target string
	original     []byte
}

var errChanged = errors.New("desktop settings changed on disk, reopen Settings")

// Open reads display settings without creating any files or directories.
func Open() (File, error) {
	root := os.Getenv("XDG_CONFIG_HOME")
	if !filepath.IsAbs(root) {
		home, err := os.UserHomeDir()
		if err != nil {
			return File{}, err
		}
		root = filepath.Join(home, ".config")
	}
	path := filepath.Join(root, "bothy", "desktop.yaml")
	target, data, err := read(path)
	if err != nil {
		return File{}, err
	}
	values := settings.Appearance{}.Validated()
	if data != nil {
		if err := decode(data, &values); err != nil {
			return File{}, fmt.Errorf("read %s: %w", path, err)
		}
	}
	return File{values: values, path: path, target: target, original: data}, nil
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

func read(path string) (string, []byte, error) {
	// #nosec G703 -- The fixed filename is relative to the user's absolute config directory.
	_, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return path, nil, nil
	}
	if err != nil {
		return "", nil, err
	}
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", nil, err
	}
	dir, err := os.OpenRoot(filepath.Dir(target))
	if err != nil {
		return "", nil, err
	}
	defer func() { _ = dir.Close() }()
	file, err := dir.OpenFile(filepath.Base(target), os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return "", nil, err
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil {
		return "", nil, err
	}
	if !info.Mode().IsRegular() {
		return "", nil, fmt.Errorf("%s must be a regular file", path)
	}
	data, err := io.ReadAll(file)
	return target, data, err
}

// Save replaces only a valid, unchanged document. A directory lock serialises
// other Bothy writers without leaving lock files in a dotfiles repository.
func (f *File) Save(next settings.Appearance) error {
	if f.path == "" || next != next.Validated() {
		return errors.New("invalid desktop settings")
	}
	if next == f.values {
		return nil
	}
	data, err := yaml.Marshal(next)
	if err != nil {
		return err
	}
	dir := filepath.Dir(f.target)
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	lock, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer func() { _ = lock.Close() }()
	if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return fmt.Errorf("lock %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, ".desktop-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	_, err = tmp.Write(data)
	if err = errors.Join(err, tmp.Close()); err != nil {
		return err
	}
	if err = f.install(tmp.Name()); err != nil {
		return err
	}
	f.original, f.values = data, next
	return nil
}

func (f *File) install(tmp string) error {
	target, current, err := read(f.path)
	if err != nil {
		return err
	}
	if target != f.target || !bytes.Equal(current, f.original) || (current == nil) != (f.original == nil) {
		return errChanged
	}
	if current == nil {
		// Link never replaces a file created by another writer since the check.
		if err := os.Link(tmp, f.target); err != nil {
			return err
		}
		f.target, err = filepath.EvalSymlinks(f.path)
		return err
	}
	info, err := os.Stat(f.target)
	if err != nil {
		return err
	}
	if info.Mode().Perm()&0222 == 0 {
		return fmt.Errorf("%s is read-only", f.target)
	}
	return os.Rename(tmp, f.target)
}

package store

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
)

// Document binds an atomic edit to a reviewed file and its symlink target.
type Document struct {
	path, target string
	original     []byte
}

// ErrChanged means the file or symlink changed since the read.
var ErrChanged = errors.New("settings changed on disk, review again")

// ConfigPath returns a dotfile location without creating the directory.
func ConfigPath(name string) (string, error) {
	if root := os.Getenv("XDG_CONFIG_HOME"); filepath.IsAbs(root) {
		return filepath.Join(root, "bothy", name), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	current := filepath.Join(home, ".bothy", name)
	if _, err = os.Lstat(current); !errors.Is(err, os.ErrNotExist) {
		return current, err
	}
	legacy := filepath.Join(home, ".config", "bothy", name)
	if _, err = os.Lstat(legacy); !errors.Is(err, os.ErrNotExist) {
		return legacy, err
	}
	return current, nil
}

// ReadDocument captures an optional document, including its absence.
func ReadDocument(path string) (Document, error) {
	target, data, err := read(path)
	return Document{path: path, target: target, original: data}, err
}

// Bytes returns the reviewed contents or nil if absent.
func (f *Document) Bytes() []byte { return bytes.Clone(f.original) }

// Path returns the selected location.
func (f *Document) Path() string { return f.path }

// Target returns the resolved location.
func (f *Document) Target() string { return f.target }

func read(path string) (string, []byte, error) {
	// #nosec G703 -- Only the user selects the document path.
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
func (f *Document) Save(data []byte) error {
	if f.path == "" {
		return errors.New("missing document path")
	}
	var err error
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
	tmp, err := os.CreateTemp(dir, ".bothy-*")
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
	f.original = bytes.Clone(data)
	return nil
}

func (f *Document) install(tmp string) error {
	target, current, err := read(f.path)
	if err != nil {
		return err
	}
	if target != f.target || !bytes.Equal(current, f.original) || (current == nil) != (f.original == nil) {
		return ErrChanged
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

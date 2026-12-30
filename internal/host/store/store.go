// Package store locks workspace files and atomically persists JSON state.
package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

// Private checks one directory or regular file without following its final
// component. Verify the containing directory separately before reading a record.
func Private(path string, directory bool) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || int(stat.Uid) != os.Getuid() || info.Mode().Perm()&0077 != 0 ||
		(directory && !info.IsDir()) || (!directory && !info.Mode().IsRegular()) {
		return errors.New("storage must be private, owned by your account and free of symlinks")
	}
	return nil
}

// Lock opens an exclusive file lock. Closing the returned file releases it.
func Lock(path string, nonblocking bool) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return nil, err
	}
	mode := syscall.LOCK_EX
	if nonblocking {
		mode |= syscall.LOCK_NB
	}
	if err = syscall.Flock(int(f.Fd()), mode); err != nil {
		err = errors.Join(err, f.Close())
		return nil, err
	}
	return f, nil
}

// Save writes JSON through a temporary file in the destination directory.
func Save(path string, value any) error {
	b, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".state-")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(f.Name()) }()
	_, err = f.Write(append(b, '\n'))
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

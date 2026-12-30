package store

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "launch.lock")
	first, err := Lock(path, false)
	if err != nil {
		t.Fatal(err)
	}
	_, busy := Lock(path, true)
	if err = first.Close(); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(busy, syscall.EWOULDBLOCK) {
		t.Fatalf("second lock = %v", busy)
	}
	next, err := Lock(path, true)
	if err != nil {
		t.Fatal(err)
	}
	if err = next.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestLockSymlink(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "launch.lock")
	to := filepath.Join(dir, "target")
	if err := os.Symlink(to, path); err != nil {
		t.Fatal(err)
	}
	if _, err := Lock(path, true); err == nil {
		t.Fatal("followed symlink")
	}
	if _, err := os.Stat(to); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("target: %v", err)
	}
}

func TestSave(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	if err := Save(path, "starting"); err != nil {
		t.Fatal(err)
	}
	if err := Save(path, "running"); err != nil {
		t.Fatal(err)
	}
	if err := Save(path, make(chan int)); err == nil {
		t.Fatal("accepted invalid state")
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "\"running\"\n" {
		t.Fatalf("saved %q, %v", data, err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("state permissions %v, %v", info, err)
	}
	blocked := filepath.Join(dir, "blocked")
	if err = os.Mkdir(blocked, 0700); err != nil {
		t.Fatal(err)
	}
	if err = Save(blocked, "invalid"); err == nil {
		t.Fatal("replaced directory")
	}
	if matches, err := filepath.Glob(filepath.Join(dir, ".state-*")); err != nil || len(matches) > 0 {
		t.Fatalf("left temporary files %v, %v", matches, err)
	}
}

func TestPrivate(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "records")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "record")
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := Private(dir, true); err != nil {
		t.Fatal(err)
	}
	if err := Private(file, false); err != nil {
		t.Fatal(err)
	}
	if Private(file, true) == nil || Private(dir, false) == nil {
		t.Fatal("wrong file type")
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(file, link); err != nil {
		t.Fatal(err)
	}
	if err := Private(link, false); err == nil {
		t.Fatal("accepted symlink")
	}
	if err := os.Chmod(file, 0640); err != nil {
		t.Fatal(err)
	}
	if err := Private(file, false); err == nil {
		t.Fatal("accepted group access")
	}
}

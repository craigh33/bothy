package approval

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"syscall"

	"github.com/craigh33/bothy/internal/store"
)

// Records always live under the OS account, independent of environment
// overrides, portable preferences and repository configuration.
type Records struct {
	dir string
}

// Local uses the account database rather than HOME, XDG paths or BOTHY_HOME.
func Local() (Records, error) {
	account, err := user.LookupId(strconv.Itoa(os.Getuid()))
	if err != nil || !filepath.IsAbs(account.HomeDir) {
		return Records{}, errors.New("cannot identify account home for project approvals")
	}
	return Records{dir: filepath.Join(account.HomeDir, ".bothy-approvals")}, nil
}

func (r Records) path(source Source) string {
	key := sha256.Sum256([]byte(source.Repository + "\x00" + source.Config))
	return filepath.Join(r.dir, fmt.Sprintf("%x.json", key))
}

func private(path string, directory bool) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || int(stat.Uid) != os.Getuid() || info.Mode().Perm()&0077 != 0 ||
		(directory && !info.IsDir()) || (!directory && !info.Mode().IsRegular()) {
		return errors.New("approval storage must be private, owned by your account and free of symlinks")
	}
	return nil
}

func (r Records) load(source Source) (Request, error) {
	var req Request
	if err := private(r.dir, true); err != nil {
		return req, err
	}
	path := r.path(source)
	if err := private(path, false); err != nil {
		return req, err
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return req, err
	}
	if err = json.Unmarshal(b, &req); err != nil {
		return Request{}, errors.New("invalid approval record")
	}
	return req, nil
}

// Grant replaces the approval for this config across all linked worktrees.
func (r Records) Grant(req Request) error {
	if err := req.Eligible(); err != nil {
		return err
	}
	if err := os.Mkdir(r.dir, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	if err := private(r.dir, true); err != nil {
		return err
	}
	return store.Save(r.path(req.Source), req)
}

// Revoke works even when the project's current configuration is invalid.
func (r Records) Revoke(source Source) error {
	if err := private(r.dir, true); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if err := os.Remove(r.path(source)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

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

	"github.com/craigh33/bothy/internal/host/store"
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

func (r Records) load(source Source) (Request, error) {
	var req Request
	if err := store.Private(r.dir, true); err != nil {
		return req, err
	}
	path := r.path(source)
	if err := store.Private(path, false); err != nil {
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
	if err := store.Private(r.dir, true); err != nil {
		return err
	}
	return store.Save(r.path(req.Source), req)
}

// Revoke works even when the project's current configuration is invalid.
func (r Records) Revoke(source Source) error {
	if err := store.Private(r.dir, true); err != nil {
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

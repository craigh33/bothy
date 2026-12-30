// Package linked inspects explicitly attached team deployments. It never
// selects a process-wide context or joins the managed workspace lifecycle.
package linked

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"strconv"

	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/host/store"
	"github.com/craigh33/bothy/internal/project/config"
	"github.com/craigh33/bothy/internal/workspace"
)

// Link identifies a private attachment for one workspace and service.
type Link struct {
	dir, name string
	w         *workspace.Workspace
}

type attachment struct {
	Target     config.ExternalWorkload `json:"target"`
	Checkout   string                  `json:"checkout"`
	Kubeconfig string                  `json:"kubeconfig"`
	Digest     string                  `json:"digest"`
	UID        string                  `json:"uid"`
	Container  string                  `json:"container"`
}

// Local uses the account home so a checkout or redirected BOTHY_HOME cannot
// supply an attachment authorising an executable kubeconfig.
func Local(w *workspace.Workspace, name string) (Link, error) {
	account, err := user.LookupId(strconv.Itoa(os.Getuid()))
	if err != nil || !filepath.IsAbs(account.HomeDir) || !config.Name.MatchString(name) {
		return Link{}, errors.New("cannot identify local service attachment")
	}
	return Link{dir: filepath.Join(account.HomeDir, ".bothy-links"), name: name, w: w}, nil
}

func (l Link) path() string {
	id := sha256.Sum256([]byte(l.w.Home + "\x00" + l.w.Owner + "\x00" + l.name))
	return filepath.Join(l.dir, fmt.Sprintf("%x.json", id))
}

// Attach verifies the trusted file and target before saving a local reference.
func (l Link) Attach(ctx context.Context, opt cluster.Options) (Health, error) {
	ref, err := l.w.LinkedService(l.name)
	if err != nil {
		return Health{}, err
	}
	if opt.Context != ref.Context || opt.Kubeconfig == "" {
		return Health{}, fmt.Errorf("attach %s requires --context %s and --kubeconfig FILE", l.name, ref.Context)
	}
	file, err := filepath.Abs(opt.Kubeconfig)
	if err != nil {
		return Health{}, err
	}
	path, err := filepath.EvalSymlinks(file)
	if err != nil {
		return Health{}, err
	}
	if err = os.Mkdir(l.dir, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return Health{}, err
	}
	if err = store.Private(l.dir, true); err != nil {
		return Health{}, err
	}
	binding := attachment{Target: ref, Checkout: l.w.CheckoutID, Kubeconfig: path}
	inspection, err := l.inspect(ctx, binding)
	if err != nil {
		return Health{}, err
	}
	return inspection.Health, store.Save(l.path(), inspection.binding)
}

// Detach forgets the local reference even if the team cluster is offline.
func (l Link) Detach() error {
	if err := store.Private(l.dir, true); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if err := os.Remove(l.path()); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// Open rechecks the checkout, declared workload, kubeconfig and Deployment UID.
func (l Link) Open(ctx context.Context) (Inspection, error) {
	ref, err := l.w.LinkedService(l.name)
	if err != nil {
		return Inspection{}, err
	}
	if err = store.Private(l.dir, true); err == nil {
		err = store.Private(l.path(), false)
	}
	if errors.Is(err, os.ErrNotExist) {
		return Inspection{}, fmt.Errorf("%s is owned by the team, run bothy attach %s first", l.name, l.name)
	}
	if err != nil {
		return Inspection{}, err
	}
	data, err := os.ReadFile(l.path())
	if err != nil {
		return Inspection{}, err
	}
	var saved attachment
	if json.Unmarshal(data, &saved) != nil || !filepath.IsAbs(saved.Kubeconfig) || saved.Target != ref ||
		saved.Checkout != l.w.CheckoutID || saved.Digest == "" || saved.UID == "" || saved.Container == "" {
		return Inspection{}, errors.New("linked target changed, review the declaration and attach again")
	}
	return l.inspect(ctx, saved)
}

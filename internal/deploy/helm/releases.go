package helm

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"

	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/deploy/manifest"
)

// ReleaseStore lists and removes releases within one workspace namespace.
type ReleaseStore interface {
	List(selector string) ([]string, error)
	Uninstall(name string) error
}

type client struct {
	patch  *manifest.Environment
	target *cluster.Target
}

func (c client) List(selector string) ([]string, error) {
	cmd := exec.CommandContext(context.Background(), "helm")
	cmd.Args = append(cmd.Args, "--kube-context", c.target.Context, "--namespace", c.target.Namespace,
		"list", "--short", "--deployed", "--failed", "--pending", "--uninstalling", "--max", "0")
	if selector != "" {
		if c.target.Attempt.ID != "" {
			selector = c.target.Selector()
		}
		cmd.Args = append(cmd.Args, "--selector", selector)
	}
	output, err := c.target.Commands.Output(cmd)
	if err != nil {
		return nil, err
	}
	return strings.Fields(output), nil
}

func (c client) Uninstall(name string) error {
	cmd := exec.CommandContext(context.Background(), "helm")
	cmd.Args = append(cmd.Args, "--kube-context", c.target.Context, "--namespace", c.target.Namespace,
		"uninstall", name, "--wait")
	return c.target.Commands.Run(cmd)
}

// Reconcile runs only after the workspace namespace has been verified.
func Reconcile(s *cluster.Target, current, previous map[string]Release) error {
	if len(previous) == 0 && len(current) == 0 {
		return nil
	}
	if s.Owner == "" || s.Namespace != "bothy-"+s.Owner {
		return errors.New("a Helm release requires a workspace namespace")
	}
	return reconcile(client{target: s}, s.Owner, current, previous)
}

func reconcile(store ReleaseStore, owner string, current, previous map[string]Release) error {
	all, err := store.List("")
	if err != nil || len(all) == 0 {
		return err
	}
	owned, err := store.List("bothy.dev/workspace=" + owner)
	if err != nil {
		return err
	}
	wanted := map[string]bool{}
	for _, r := range current {
		if slices.Contains(all, r.Name) && !slices.Contains(owned, r.Name) {
			return fmt.Errorf("refusing to upgrade unowned Helm release %s in bothy-%s", r.Name, owner)
		}
		wanted[r.Name] = true
	}
	for _, r := range previous {
		if !wanted[r.Name] && slices.Contains(owned, r.Name) {
			if err = store.Uninstall(r.Name); err != nil {
				return err
			}
		}
	}
	return nil
}

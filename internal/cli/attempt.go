package cli

import (
	"errors"

	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/workspace"
)

func (cmd *invocation) attemptFlags(action string) error {
	if !cmd.flags.Changed("attempt") {
		return nil
	}
	if cmd.flags.Changed("environment") || cmd.flags.Changed("workspace") || cmd.agent || cmd.repair {
		return errors.New("--attempt cannot be combined with --environment, --workspace, --agent or --repair")
	}
	if action == actionPlan || action == actionUp {
		if cmd.target.Context == "" || cmd.target.Runtime != "" && cmd.target.Runtime != cluster.Existing ||
			cmd.target.Cluster != "" {
			return errors.New("runner attempts need an explicit existing --context")
		}
	}
	environment, err := (cluster.Attempt{ID: cmd.target.Attempt}).Environment()
	cmd.environment = environment
	return err
}

func (cmd *invocation) openAttempt(w *workspace.Workspace, action string, args []string) (err error) {
	lock, err := w.Open(cmd.environment, "", true)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, lock.Close()) }()
	if err = w.CheckCheckout(); err != nil {
		return err
	}
	if action == actionUp {
		if w.State.Namespace != "" {
			return errors.New("runner workspace already used, choose a fresh --attempt ID")
		}
		return cmd.execute(action, args, *w, false)
	}
	if w.State.Attempt.ID != cmd.target.Attempt || w.State.Path != w.File || !w.State.Attempt.Valid() {
		return errors.New("runner attempt is not recorded in this checkout and BOTHY_HOME")
	}
	if err = w.SelectRuntime(cmd.target); err != nil {
		return err
	}
	if err = w.GuardAttempt(); err != nil {
		return err
	}
	return cmd.execute(action, args, *w, false)
}

package cli

import (
	"errors"
	"os"
	"os/exec"
	"reflect"
	"slices"
	"strings"

	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/workspace"
	"github.com/craigh33/bothy/internal/workspace/approval"
)

// Keep each operation bound to its initial approval, even if a developer
// approves a different request while a job is running.
func (cmd *invocation) openAgent(w *workspace.Workspace, namespace, action string, args []string) error {
	if err := w.Inspect(cmd.environment, namespace); err != nil {
		return err
	}
	initial := w.State
	if initial.Phase == "watching" || initial.WatchID != "" || initial.WatchConfig || len(initial.DevServices) != 0 {
		return errors.New("end the development session manually before using agent mode")
	}
	if action != actionUp {
		if initial.Namespace != w.Namespace || initial.Path != w.File || initial.Runtime == "" ||
			initial.Cluster == "" {
			return errors.New("start this workspace with an approved up first")
		}
		cmd.opt.Profile, cmd.opt.Published = initial.Profile, initial.Published
	}
	records, err := approval.Local()
	if err != nil {
		return err
	}
	if err = agentEnvironment(); err != nil {
		return err
	}
	return cmd.runAgent(w, action, args, func() (approval.Review, error) {
		return records.Inspect(w.Home, cmd.environment, w.Namespace, cmd.opt, cmd.target)
	})
}

func (cmd *invocation) runAgent(
	w *workspace.Workspace,
	action string,
	args []string,
	lookup func() (approval.Review, error),
) (err error) {
	initial := w.State
	current, err := lookup()
	if err != nil {
		return errors.New("cannot verify project approval, run bothy trust status")
	}
	if err = agentAccess(current, action, args); err != nil {
		return err
	}
	if action == actionRestart && (initial.Phase != "running" || !slices.Contains(initial.Selected, args[0])) {
		return errors.New("restart requires a deployed project")
	}
	w.ApprovalID, err = current.Current.LaunchID()
	if err != nil {
		return err
	}
	if action != actionUp && initial.ApprovalID != w.ApprovalID {
		return errors.New(
			"saved launch does not match this approval, review bothy trust status and run bothy up --agent",
		)
	}
	cmd.opt.ReviewRoot = current.CheckoutRoot
	cmd.target.Runtime = current.Current.Plan.Runtime
	w.Approval = func() error {
		latest, err := lookup()
		if err != nil {
			return errors.New("cannot recheck project approval, run bothy trust status")
		}
		return current.Current.Recheck(latest)
	}
	w.Commands = agentCommands{delegate: w.Commands, check: w.Approval}

	// Never stop another developer's watcher to acquire an agent launch lock.
	lock, err := w.Open(cmd.environment, w.Namespace, true)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, lock.Close()) }()
	if !reflect.DeepEqual(initial, w.State) {
		return errors.New("saved workspace changed during review")
	}
	if err := w.Approval(); err != nil {
		return err
	}
	if err := cmd.execute(action, args, *w, false); err != nil {
		// A tool error can wrap private chart paths or edited configuration.
		if denied := w.Approval(); denied != nil {
			return denied
		}
		return err
	}
	return nil
}

func agentAccess(review approval.Review, action string, args []string) error {
	if !review.Approved {
		return errors.New("approval required: " + review.Reason + ", run bothy trust status")
	}
	if !slices.Contains(review.Current.Commands, action) {
		return errors.New("action outside approved commands")
	}
	if action != actionRestart {
		return nil
	}
	for _, service := range review.Current.Plan.Services {
		if service.Enabled && service.Name == args[0] {
			return nil
		}
	}
	return errors.New("restart requires an enabled, approved project")
}

// Bothy may pass these settings to tools that select a different cluster,
// registry, provisioning input or source than the reviewed managed launch.
func agentEnvironment() error {
	for _, variable := range os.Environ() {
		key, value, _ := strings.Cut(variable, "=")
		if value == "" {
			continue
		}
		if strings.HasPrefix(key, "SKAFFOLD_") || strings.HasPrefix(key, "HELM_KUBE") ||
			strings.HasPrefix(key, "SEALED_SECRETS_") {
			return errors.New("remove tool overrides before using agent mode")
		}
		switch key {
		case "KIND_CONFIG",
			"DOCKER_HOST",
			"DOCKER_CONTEXT",
			"CONTAINER_HOST",
			"POSTGRES_DUMP",
			"POST_RESTORE_SQL",
			"SEED_FILE":
			return errors.New("remove cluster or data overrides before using agent mode")
		}
	}
	return nil
}

// Check each child command, including chart pulls, prerequisite jobs and
// Skaffold itself. These can run long after a launch started.
type agentCommands struct {
	delegate cluster.Runner
	check    func() error
}

func (r agentCommands) Run(cmd *exec.Cmd) error {
	if err := r.check(); err != nil {
		return err
	}
	return r.delegate.Run(cmd)
}

func (r agentCommands) Output(cmd *exec.Cmd) (string, error) {
	if err := r.check(); err != nil {
		return "", err
	}
	return r.delegate.Output(cmd)
}

// RunStarted is reserved for monitored development sessions, which can
// execute later rebuilds without another approval check.
func (agentCommands) RunStarted(_ *exec.Cmd, _ func()) error {
	return errors.New("agent mode does not support development sessions")
}

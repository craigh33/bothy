package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"

	"github.com/craigh33/bothy/internal/deploy/skaffold"
	"github.com/craigh33/bothy/internal/project/config"
)

func (cmd *invocation) skaffoldArgs(args []string) error {
	if len(args) != 2 || !slices.Contains([]string{actionPlan, "run", actionDev, "delete"}, args[0]) ||
		!config.Name.MatchString(args[1]) {
		return errors.New("usage: bothy skaffold plan|run|dev|delete NAME")
	}
	if args[0] == actionPlan {
		if cmd.allowHooks || cmd.allowBuild || cmd.target.Context != "" || cmd.target.Kubeconfig != "" {
			return errors.New("offline plans accept only --file and --json")
		}
	} else if cmd.asJSON || cmd.target.Context == "" || cmd.target.Kubeconfig == "" {
		return errors.New("live Skaffold commands require --context and --kubeconfig, without --json")
	}
	return nil
}

func (cmd *invocation) skaffold(home, action, name string) error {
	plan, err := skaffold.Preview(cmd.opt.File, name)
	if err != nil {
		return err
	}
	if cmd.asJSON {
		return json.NewEncoder(os.Stdout).Encode(plan)
	}
	fmt.Fprintf(os.Stdout,
		"Skaffold %s · %s · %s/%s\nModules: %s\n",
		name,
		plan.File,
		plan.Context,
		plan.Namespace,
		strings.Join(plan.Modules, ", "),
	)
	if plan.Profile != "" {
		fmt.Fprintln(os.Stdout, "Profile:", plan.Profile)
	}
	for _, b := range plan.Builds {
		fmt.Fprintf(os.Stdout, "Build: %s · image %s · context %s · Dockerfile %s · no push\n",
			b.Module, b.Image, b.Context, b.Dockerfile)
	}
	for _, group := range []struct {
		name  string
		items []string
	}{
		{"Dependencies", plan.Dependencies}, {"Hooks", plan.Hooks}, {"Resources", plan.Resources}, {"Forwards", plan.Forwards},
	} {
		if len(group.items) > 0 {
			fmt.Fprintln(os.Stdout, group.name+":", strings.Join(group.items, ", "))
		}
	}
	if action == actionPlan {
		return nil
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	allow := skaffold.Permissions{Hooks: cmd.allowHooks, Build: cmd.allowBuild}
	return plan.Execute(ctx, cmd.commands, home, action, cmd.target, allow)
}

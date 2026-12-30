package cli

import (
	"fmt"
	"os"

	"github.com/craigh33/bothy/internal/cli/output"
	"github.com/craigh33/bothy/internal/project/config"
	"github.com/craigh33/bothy/internal/workspace"
)

func (cmd *invocation) services(action string, args []string, w *workspace.Workspace) error {
	if action == actionServices && !cmd.reset {
		rows, err := w.ServiceInventory(cmd.opt)
		if err != nil {
			return err
		}
		return output.Services(os.Stdout, cmd.asJSON, rows)
	}
	cfg, err := config.Read(w.File, false)
	if err != nil {
		return err
	}
	var saved map[string]bool
	if cmd.reset {
		saved, err = w.ServiceOverrides()
		if err != nil {
			return err
		}
		action = "reset"
	}
	for _, name := range args {
		if !cmd.reset {
			if err = cfg.External.RequireManaged(name); err != nil {
				return err
			}
		}
		if _, ok := saved[name]; cfg.Projects[name] == nil && !ok {
			return fmt.Errorf("unknown service %s", name)
		}
	}
	if err = w.SetServices(args, action); err != nil {
		return err
	}
	fmt.Fprintln(os.Stdout, "Selection saved for bothy dev --watch-config or the next bothy up or dev.")
	return nil
}

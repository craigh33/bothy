package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"text/tabwriter"

	"github.com/craigh33/bothy/internal/project/config"
	"github.com/craigh33/bothy/internal/workspace"
)

func (cmd *invocation) services(action string, args []string, w *workspace.Workspace) error {
	if action == actionServices && !cmd.reset {
		rows, err := w.ServiceInventory(cmd.opt)
		if err != nil {
			return err
		}
		return listServices(os.Stdout, cmd.asJSON, rows)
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

func listServices(out io.Writer, asJSON bool, rows []workspace.ServiceSelection) error {
	if asJSON {
		return json.NewEncoder(out).Encode(rows)
	}
	table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	if _, err := fmt.Fprintln(table, "SERVICE\tOWNER\tENABLED\tOVERRIDE\tSOURCE"); err != nil {
		return err
	}
	for _, row := range rows {
		if row.Owner != config.OwnerBothy {
			if _, err := fmt.Fprintf(table, "%s\t%s\t-\t-\t%s\n", row.Name, row.Owner, row.Source); err != nil {
				return err
			}
			continue
		}
		if row.Image != "" {
			row.Source += " " + row.Image
		}
		if _, err := fmt.Fprintf(
			table,
			"%s\t%s\t%t\t%s\t%s\n",
			row.Name,
			row.Owner,
			row.Enabled,
			row.Override,
			row.Source,
		); err != nil {
			return err
		}
	}
	return table.Flush()
}

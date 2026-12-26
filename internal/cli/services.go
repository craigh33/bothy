package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"text/tabwriter"

	"github.com/craigh33/bothy/internal/config"
	"github.com/craigh33/bothy/internal/workspace"
)

type serviceSelection struct {
	Name     string `json:"name"`
	Enabled  bool   `json:"enabled"`
	Override string `json:"override"`
	Source   string `json:"source"`
}

func (cmd *invocation) services(action string, args []string, w *workspace.Workspace) error {
	cfg, err := config.Read(w.File, false)
	if err != nil {
		return err
	}
	opt := cmd.opt
	if action == actionServices {
		opt.Enabled, err = w.ServiceOverrides()
		if err != nil {
			return err
		}
		if !cmd.reset {
			opt.File, opt.Sources = w.File, w.State.Sources
			return listServices(os.Stdout, cmd.asJSON, cfg, opt)
		}
		action = "reset"
	}
	for _, name := range args {
		if _, saved := opt.Enabled[name]; cfg.Projects[name] == nil && (!cmd.reset || !saved) {
			return fmt.Errorf("unknown service %s", name)
		}
	}
	if err = w.SetServices(args, action); err != nil {
		return err
	}
	fmt.Fprintln(os.Stdout, "Selection saved for bothy dev --watch-config or the next bothy up or dev.")
	return nil
}

func listServices(out io.Writer, asJSON bool, cfg config.Config, opt config.Options) error {
	if err := cfg.Resolve(opt); err != nil {
		return err
	}
	rows := make([]serviceSelection, 0, len(cfg.Projects))
	for _, name := range slices.Sorted(maps.Keys(cfg.Projects)) {
		p := cfg.Projects[name]
		row := serviceSelection{Name: name, Enabled: *p.Deploy, Override: defaultChoice}
		if enabled, ok := opt.Enabled[name]; ok {
			row.Override = "disabled"
			if enabled {
				row.Override = "enabled"
			}
		}
		switch {
		case !row.Enabled:
			row.Source = "none"
		case *p.Build:
			row.Source = "local"
		case p.Helm != nil && p.Image == "":
			row.Source = "chart"
		default:
			row.Source = "published"
		}
		rows = append(rows, row)
	}
	if asJSON {
		return json.NewEncoder(out).Encode(rows)
	}
	table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	if _, err := fmt.Fprintln(table, "SERVICE\tENABLED\tOVERRIDE\tSOURCE"); err != nil {
		return err
	}
	for _, row := range rows {
		if _, err := fmt.Fprintf(
			table,
			"%s\t%t\t%s\t%s\n",
			row.Name,
			row.Enabled,
			row.Override,
			row.Source,
		); err != nil {
			return err
		}
	}
	return table.Flush()
}

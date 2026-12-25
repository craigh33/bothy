package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/craigh33/bothy/internal/status"
	"github.com/craigh33/bothy/internal/workspace"
)

func listWorkspaces(home string, states []workspace.State, asJSON bool) error {
	rows := status.Summaries(context.Background(), home, states)
	if asJSON {
		return json.NewEncoder(os.Stdout).Encode(rows)
	}
	if len(rows) == 0 {
		fmt.Fprintln(os.Stdout, "No workspaces yet. Run bothy up in a project.")
		return nil
	}
	table := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	if _, err := fmt.Fprintln(table, "PROJECT\tID\tRUNTIME\tCLUSTER\tREADY\tSTATUS\tCONFIG"); err != nil {
		return err
	}
	for _, r := range rows {
		count := "-"
		if r.Ready != nil {
			count = fmt.Sprintf("%d/%d", *r.Ready, *r.Total)
		}
		if len(r.Offline) > 0 {
			r.Phase += " (offline: " + strings.Join(r.Offline, ", ") + ")"
		}
		if r.Missing {
			r.Path += " (missing)"
		}
		if _, err := fmt.Fprintf(
			table,
			"%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
			r.Selector,
			r.ID,
			r.Runtime,
			r.Cluster,
			count,
			r.Phase,
			r.Path,
		); err != nil {
			return err
		}
	}
	return table.Flush()
}

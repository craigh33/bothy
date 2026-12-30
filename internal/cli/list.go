package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/craigh33/bothy/internal/workspace"
	"github.com/craigh33/bothy/internal/workspace/status"
)

func listWorkspaces(home string, asJSON, offline bool, out, warnings io.Writer) error {
	list, err := workspace.List(home)
	if err != nil {
		return err
	}
	if list.Unreadable != nil {
		fmt.Fprintln(warnings, "bothy:", list.Unreadable)
	}
	var rows []status.Summary
	if offline {
		rows = status.SavedSummaries(list.States)
	} else {
		rows = status.Summaries(context.Background(), home, list.States)
	}
	if asJSON {
		return json.NewEncoder(out).Encode(rows)
	}
	if len(rows) == 0 {
		message := "No workspaces yet. Run bothy up in a project."
		if list.Unreadable != nil {
			message = "No readable workspaces."
		}
		_, err = fmt.Fprintln(out, message)
		return err
	}
	table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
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

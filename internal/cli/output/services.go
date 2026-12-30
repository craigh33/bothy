package output

import (
	"encoding/json"
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/craigh33/bothy/internal/project/config"
	"github.com/craigh33/bothy/internal/workspace"
)

func Services(out io.Writer, asJSON bool, rows []workspace.ServiceSelection) error {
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

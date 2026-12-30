package output

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/craigh33/bothy/internal/workspace/status"
)

func Status(out io.Writer, asJSON, metrics bool, rows []status.Service) error {
	if asJSON {
		return json.NewEncoder(out).Encode(rows)
	}
	if len(rows) == 0 {
		_, err := fmt.Fprintln(out, "No deployments. Start with bothy up.")
		return err
	}

	table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	if _, err := fmt.Fprint(table, "SERVICE\tSOURCE\tREADY\tRESTARTS\tSTATUS\tHOST PORTS"); err != nil {
		return err
	}
	if metrics {
		if _, err := fmt.Fprint(table, "\tCPU (m)\tRAM (MiB)"); err != nil {
			return err
		}
	}
	if _, err := fmt.Fprintln(table); err != nil {
		return err
	}
	for _, row := range rows {
		if _, err := fmt.Fprintf(
			table,
			"%s\t%s\t%d/%d\t%d\t%s\t%s",
			row.Name,
			row.Source,
			row.Ready,
			row.Desired,
			row.Restarts,
			row.Status,
			strings.Join(row.Ports, ", "),
		); err != nil {
			return err
		}
		if metrics {
			usage := "\t-\t-"
			if row.Usage != nil {
				const bytesPerMiB = 1 << 20
				usage = fmt.Sprintf("\t%.1f\t%.1f", row.Usage.CPU, float64(row.Usage.Memory)/bytesPerMiB)
			}
			if _, err := fmt.Fprint(table, usage); err != nil {
				return err
			}
		}
		if _, err := fmt.Fprintln(table); err != nil {
			return err
		}
	}
	return table.Flush()
}

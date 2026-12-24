package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/craigh33/bothy/internal/command"
	"github.com/craigh33/bothy/internal/status"
	"github.com/craigh33/bothy/internal/workspace"
)

func printStatus(w *workspace.Workspace, pods, metrics, asJSON bool) error {
	if pods {
		if asJSON || metrics {
			return errors.New("use --pods separately from --json and --metrics")
		}
		if err := command.Run(w.Kube("get", "deployments,pods")); err != nil {
			return err
		}
		workspace.PrintPorts(w.State.Ports)
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	rows, err := status.Services(ctx, w)
	if err == nil && metrics {
		err = status.Measure(ctx, w, rows)
	}
	if err != nil {
		return err
	}
	if asJSON {
		return json.NewEncoder(os.Stdout).Encode(rows)
	}
	if len(rows) == 0 {
		fmt.Println("No deployments. Start with bothy up.")
		return nil
	}
	table := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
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
			if row.Usage == nil {
				if _, err := fmt.Fprint(table, "\t-\t-"); err != nil {
					return err
				}
			} else {
				if _, err := fmt.Fprintf(
					table,
					"\t%.1f\t%.1f",
					row.Usage.CPU,
					float64(row.Usage.Memory)/(1<<20),
				); err != nil {
					return err
				}
			}
		}
		if _, err := fmt.Fprintln(table); err != nil {
			return err
		}
	}
	return table.Flush()
}

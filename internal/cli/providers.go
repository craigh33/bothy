package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/craigh33/bothy/internal/deploy/cluster"
)

func listProviders(out io.Writer, asJSON bool) error {
	providers := cluster.Providers()
	if asJSON {
		return json.NewEncoder(out).Encode(providers)
	}
	table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	if _, err := fmt.Fprintln(table, "RUNTIME\tCLUSTER\tDEFAULT CONTEXT\tBUILDS\tPROVIDER"); err != nil {
		return err
	}
	for _, p := range providers {
		owner, ctx, build := "existing", p.Context, p.ImageMode
		if p.Managed {
			owner, ctx, build = "managed", "automatic", "built-in"
		}
		if ctx == "" {
			ctx = "--context NAME"
		}
		if build == "" {
			build = "--registry required"
		}
		if _, err := fmt.Fprintf(table, "%s\t%s\t%s\t%s\t%s\n", p.Name, owner, ctx, build, p.Description); err != nil {
			return err
		}
	}
	if err := table.Flush(); err != nil {
		return err
	}
	_, err := fmt.Fprintln(out, "\nCloud services: bothy addons --provider aws|azure|gcp")
	return err
}

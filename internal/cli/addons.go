package cli

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/craigh33/bothy/internal/config"
)

func listAddons(asJSON bool) error {
	services := config.Services()
	if asJSON {
		// #nosec G117 -- The built-in catalog contains Kubernetes Secret names and key names only.
		return json.NewEncoder(os.Stdout).Encode(services)
	}
	table := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	if _, err := fmt.Fprintln(table, "ADD-ON\tSERVICE PORTS\tHOST PORTS\tSECRET\tDESCRIPTION"); err != nil {
		return err
	}
	for _, name := range slices.Sorted(maps.Keys(services)) {
		service := services[name]
		var ports, local []string
		for _, p := range service.Ports {
			ports = append(ports, strconv.Itoa(p.Port))
			if p.Local != 0 {
				local = append(local, strconv.Itoa(p.Local))
			}
		}
		if _, err := fmt.Fprintf(
			table,
			"%s\t%s\t%s\t%s\t%s\n",
			name,
			strings.Join(ports, ", "),
			strings.Join(local, ", "),
			service.Secret,
			service.Description,
		); err != nil {
			return err
		}
	}
	return table.Flush()
}

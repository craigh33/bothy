package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/craigh33/bothy/internal/project/config"
)

func listAddons(out io.Writer, asJSON bool, provider string) error {
	services := config.Services()
	if provider != "" {
		maps.DeleteFunc(services, func(_ string, service config.Service) bool { return service.Provider != provider })
		if len(services) == 0 {
			return fmt.Errorf("unknown cloud provider %q, choose aws, azure or gcp", provider)
		}
	}
	if asJSON {
		// #nosec G117 -- The built-in catalog contains Kubernetes Secret names and key names only.
		return json.NewEncoder(out).Encode(services)
	}
	table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	if _, err := fmt.Fprintln(table, "ADD-ON\tPROVIDER\tSERVICE PORTS\tHOST PORTS\tSECRET\tDESCRIPTION"); err != nil {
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
			"%s\t%s\t%s\t%s\t%s\t%s\n",
			name,
			service.Provider,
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

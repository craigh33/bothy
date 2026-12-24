package cli

import (
	"errors"
	"fmt"
	"slices"

	"github.com/spf13/pflag"

	"github.com/craigh33/bothy/internal/config"
)

type invocation struct {
	flags                                     *pflag.FlagSet
	opt                                       config.Options
	addons, connect                           []string
	image, composeFile, backend, cluster      string
	db                                        databaseCommand
	port, tail                                int
	previous, follow, warnings, pods, metrics bool
	clone, asJSON, repair                     bool
	selector, environment                     string
}

func (cmd *invocation) parse(action string, args []string) error {
	cmd.flags = pflag.NewFlagSet("bothy "+action, pflag.ContinueOnError)
	cmd.flags.Usage = func() { fmt.Println("Usage: bothy " + action + " [options]"); cmd.flags.PrintDefaults() }
	if !slices.Contains([]string{"init", "list", "proxy", "addons"}, action) {
		cmd.flags.StringVarP(&cmd.opt.File, "file", "f", "", "path to bothy.yaml")
		cmd.flags.StringVarP(&cmd.selector, "workspace", "w", "", "project[@environment] or ID from bothy list")
		cmd.flags.StringVarP(&cmd.environment, "environment", "e", "", "isolated environment for this config")
	}
	if slices.Contains([]string{"list", "ports", "addons", "status"}, action) {
		cmd.flags.BoolVar(&cmd.asJSON, "json", false, "machine-readable output")
	}
	switch action {
	case "status":
		cmd.flags.BoolVar(&cmd.pods, "pods", false, "show Kubernetes deployment and pod details")
		cmd.flags.BoolVar(&cmd.metrics, "metrics", false, "include service CPU and memory from local node summaries")
	case "events":
		cmd.flags.BoolVar(&cmd.warnings, "warnings", false, "show warning events only")
	case "logs":
		cmd.flags.BoolVar(&cmd.follow, "follow", true, "stream live log lines")
		cmd.flags.BoolVar(&cmd.previous, "previous", false, "read logs from the previous container")
		cmd.flags.IntVar(&cmd.tail, "tail", 100, "number of recent lines, or -1 for all")
	case "ports":
		cmd.flags.BoolVar(&cmd.repair, "repair", false, "reconnect missing forwards without redeploying")
	case "proxy":
		cmd.flags.IntVar(&cmd.port, "port", 8888, "loopback HTTP port")
	case "discover":
		cmd.flags.BoolVar(&cmd.clone, "clone", false, "clone missing sibling repos from trusted configuration")
	case "init":
		cmd.flags.StringSliceVar(&cmd.addons, "addons", nil, "start comma-separated services from bothy addons")
		cmd.flags.StringSliceVar(
			&cmd.connect,
			"connect",
			nil,
			"start services and supply their connection settings to one project",
		)
		cmd.flags.StringVar(&cmd.image, "image", "", "published image")
		cmd.flags.StringVar(&cmd.composeFile, "compose", "", "import a Compose file")
		cmd.flags.IntVar(&cmd.port, "port", 0, "container TCP port")
	case "up", "dev", "render", "doctor":
		cmd.flags.StringVar(&cmd.backend, "runtime", "", "kind or apple")
		cmd.flags.StringVar(&cmd.cluster, "cluster", "", "dedicated cluster name")
		cmd.flags.StringVar(&cmd.opt.Profile, "profile", "", "select a group of projects")
		cmd.flags.BoolVar(&cmd.opt.Published, "published", false, "use published images")
	case "db":
		cmd.flags.StringVar(&cmd.db.service, "service", "postgres", "postgres, postgis or mysql (connect only)")
		cmd.flags.StringVar(&cmd.db.input, "input", "", "SQL seed file or snapshot to restore")
		cmd.flags.StringVar(&cmd.db.output, "output", "", "new snapshot path")
		cmd.flags.StringVar(&cmd.db.name, "name", "", "snapshot name in this workspace")
		cmd.flags.StringVar(&cmd.db.from, "from", "", "source workspace for a named restore")
		cmd.flags.BoolVar(&cmd.db.asJSON, "json", false, "list saved snapshots as JSON")
		cmd.flags.BoolVar(&cmd.db.replace, "replace", false, "replace archived objects in the local database")
	case "addons", "ui", "list", "shell", "restart", "use", "down":
	default:
		return fmt.Errorf("unknown command %q, run bothy --help", action)
	}
	if err := cmd.flags.Parse(args); err != nil {

		return err
	}
	args = cmd.flags.Args()
	switch action {
	case "logs", "shell", "restart":
		if action == "logs" && cmd.tail < -1 {
			return errors.New("--tail must be -1 or nonnegative")
		}
		if len(args) != 1 || !config.Name.MatchString(args[0]) {
			return fmt.Errorf("usage: bothy %s SERVICE", action)
		}
	case "dev", "discover":
		cmd.opt.Services = args
	case "use":
		if len(args) < 2 || !slices.Contains([]string{"published", "local", "default"}, args[0]) {
			return errors.New("usage: bothy use local|published|default SERVICE…")
		}
	case "db":
		if (cmd.flags.Changed("from") && cmd.db.from == "") || (cmd.flags.Changed("name") && cmd.db.name == "") {
			return errors.New("provide a non-empty snapshot or source workspace name")
		}
		if len(args) < 1 || len(args) > 2 ||
			!slices.Contains([]string{"connect", "seed", "snapshot", "snapshots", "restore"}, args[0]) {
			return errors.New("usage: bothy db connect|seed|snapshot|snapshots|restore [DATABASE]")
		}
	default:
		if len(args) > 0 {
			return fmt.Errorf("unexpected argument %q", args[0])
		}
	}
	return nil
}

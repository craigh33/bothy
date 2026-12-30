package cli

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"time"

	"github.com/spf13/pflag"

	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/project/config"
)

type invocation struct {
	timeout                                   time.Duration
	commands                                  cluster.Runner
	flags                                     *pflag.FlagSet
	opt                                       config.Options
	library, apply                            string
	addons, connect                           []string
	image, composeFile                        string
	target                                    cluster.Options
	db                                        databaseCommand
	port, tail                                int
	previous, follow, warnings, pods, metrics bool
	openPreview, sharePreview                 bool
	clone, asJSON, repair, offline, agent     bool
	once                                      bool
	selector, environment                     string
	provider                                  string
	reset, watchConfig                        bool
	allowHooks, allowBuild                    bool
}

func (cmd *invocation) parse(action string, args []string) error {
	cmd.flags = pflag.NewFlagSet("bothy "+action, pflag.ContinueOnError)
	cmd.flags.Usage = func() {
		fmt.Fprintln(os.Stdout, "Usage: bothy "+action+" [options]")
		cmd.flags.PrintDefaults()
	}
	if action == actionSkaffold || action == actionInfra {
		cmd.flags.StringVarP(&cmd.opt.File, "file", "f", "", "path to bothy.yaml")
	} else if !slices.Contains([]string{actionInit, actionList, actionProxy, actionAddons, actionProviders}, action) {
		cmd.flags.StringVarP(&cmd.opt.File, "file", "f", "", "path to bothy.yaml")
		cmd.flags.StringVarP(&cmd.selector, "workspace", "w", "", "project[@environment] or ID from bothy list")
		cmd.flags.StringVarP(&cmd.environment, "environment", "e", "", "isolated environment for this config")
	}
	if slices.Contains(
		[]string{
			actionPublish, actionListen, actionInvoke, actionInfra, actionSettings, actionWait,
			actionCheck,
			actionList,
			actionPorts,
			actionAddons,
			actionProviders,
			actionStatus,
			actionServices,
			actionPreview,
			actionPlan,
			actionTrust,
			actionSkaffold,
		},
		action,
	) {
		cmd.flags.BoolVar(&cmd.asJSON, "json", false, "machine-readable output")
	}
	if slices.Contains(
		[]string{actionUp, actionDev, actionWait, actionStatus, actionPorts, actionRestart, actionDown},
		action,
	) {
		cmd.flags.BoolVar(&cmd.agent, "agent", false, "require matching local project approval")
	}
	if slices.Contains([]string{actionPlan, actionUp, actionWait, actionStatus, actionPorts, actionDown}, action) {
		cmd.flags.StringVar(
			&cmd.target.Attempt,
			"attempt",
			"",
			"unique ID for a CI runner attempt on an existing cluster",
		)
	}
	if action == actionDev {
		cmd.flags.BoolVar(
			&cmd.watchConfig,
			"watch-config",
			false,
			"reload workspace switches and YAML configuration on save",
		)
	}
	if err := cmd.commandFlags(action); err != nil {
		return err
	}
	if err := cmd.flags.Parse(args); err != nil {
		return err
	}
	for _, key := range []string{"runtime", "cluster", "context", "kubeconfig", "registry"} {
		if cmd.flags.Changed(key) && cmd.flags.Lookup(key).Value.String() == "" {
			return fmt.Errorf("provide a non-empty --%s", key)
		}
	}
	if err := cmd.attemptFlags(action); err != nil {
		return err
	}
	if cmd.openPreview && (cmd.sharePreview || cmd.asJSON) {
		return errors.New("use --open separately in an interactive terminal")
	}
	if cmd.agent && (action == actionDev || cmd.watchConfig || cmd.repair) {
		return errors.New("agent mode does not support dev, configuration watching or port repair")
	}
	return cmd.validateArgs(action, cmd.flags.Args())
}

func (cmd *invocation) commandFlags(action string) error {
	switch action {
	case actionInfra, actionSettings:
		cmd.settingsFlags(action)
	case actionSkaffold:
		cmd.flags.StringVar(&cmd.target.Context, "context", "", "trusted context matching the team pipeline")
		cmd.flags.StringVar(&cmd.target.Kubeconfig, "kubeconfig", "", "explicit trusted kubeconfig file")
		cmd.flags.BoolVar(&cmd.allowHooks, "allow-hooks", false, "allow reviewed Skaffold host hooks")
		cmd.flags.BoolVar(&cmd.allowBuild, "allow-build", false, "allow reviewed local Dockerfile builds on Kind")
	case actionPublish, actionListen, actionInvoke, actionAttach, actionStatus, actionEvents, actionLogs:
		cmd.inspectionFlags(action)
	case actionList:
		cmd.flags.BoolVar(&cmd.offline, "offline", false, "show saved workspaces without checking live status")
	case actionServices:
		cmd.flags.BoolVar(&cmd.reset, "reset", false, "clear saved overrides for the named services or all services")
		cmd.flags.StringVar(&cmd.opt.Profile, "profile", "", "preview services selected by a profile")
	case actionAddons:
		cmd.flags.StringVar(
			&cmd.provider,
			"provider",
			"",
			"filter local services by cloud provider (aws, azure or gcp)",
		)
	case actionWait:
		cmd.flags.DurationVar(&cmd.timeout, "timeout", 2*time.Minute, "maximum time to wait")
	case actionPorts:
		cmd.flags.BoolVar(&cmd.repair, "repair", false, "reconnect missing forwards without redeploying")
	case actionProxy:
		const defaultProxyPort = 8888
		cmd.flags.IntVar(&cmd.port, "port", defaultProxyPort, "loopback HTTP port")
	case actionDiscover:
		cmd.flags.BoolVar(&cmd.clone, "clone", false, "clone missing sibling repos from trusted configuration")
	case actionInit:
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
	case actionUp, actionDev, actionRender, actionDoctor, actionPlan, actionTrust:
		cmd.launchFlags()
	case actionDB:
		cmd.flags.StringVar(&cmd.db.service, "service", postgresService, "postgres, postgis or mysql (connect only)")
		cmd.flags.StringVar(&cmd.db.input, "input", "", "SQL seed file or snapshot to restore")
		cmd.flags.StringVar(&cmd.db.output, "output", "", "new snapshot path")
		cmd.flags.StringVar(&cmd.db.name, "name", "", "snapshot name in this workspace")
		cmd.flags.StringVar(&cmd.db.from, "from", "", "source workspace for a named restore")
		cmd.flags.BoolVar(&cmd.db.asJSON, "json", false, "list saved snapshots as JSON")
		cmd.flags.BoolVar(&cmd.db.replace, "replace", false, "replace archived objects in the local database")
	case actionPreview:
		cmd.flags.BoolVar(&cmd.openPreview, "open", false, "review and open the configured HTTPS address in a browser")
		cmd.flags.BoolVar(
			&cmd.sharePreview,
			"share",
			false,
			"review platform sharing and confirm publication (--json reviews only)",
		)
	case actionEnable,
		actionCheck,
		actionDetach,
		actionDisable,
		actionProviders,
		actionUI,
		actionShell,
		actionRestart,
		actionUse,
		actionDown:
	default:
		return fmt.Errorf("unknown command %q, run bothy --help", action)
	}
	return nil
}

func (cmd *invocation) launchFlags() {
	cmd.flags.StringVar(&cmd.target.Runtime, "runtime", "", "runtime name from bothy providers")
	cmd.flags.StringVar(
		&cmd.target.Context,
		"context",
		"",
		"existing Kubernetes context (implies --runtime kubeconfig)",
	)
	cmd.flags.StringVar(
		&cmd.target.Kubeconfig,
		"kubeconfig",
		"",
		"trusted kubeconfig path (defaults to KUBECONFIG or ~/.kube/config)",
	)
	cmd.flags.StringVar(
		&cmd.target.Registry,
		"registry",
		"",
		"push builds to this registry prefix for this invocation",
	)
	cmd.flags.StringVar(&cmd.target.Cluster, "cluster", "", "dedicated Kind or Apple cluster name")
	cmd.flags.StringVar(&cmd.opt.Profile, "profile", "", "select a group of projects")
	cmd.flags.BoolVar(&cmd.opt.Published, "published", false, "use published images")
}

func (cmd *invocation) inspectionFlags(action string) {
	switch action {
	case actionListen, actionPublish:
		if action == actionListen {
			cmd.flags.BoolVar(&cmd.once, "once", false, "poll once and process at most one message")
		}
		cmd.flags.Usage = func() {
			if action == actionListen {
				fmt.Fprintln(os.Stdout, "Usage: bothy listen SERVICE [--once] [options]")
			} else {
				fmt.Fprintln(os.Stdout, "Usage: bothy publish SERVICE FILE [options]")
			}
			cmd.flags.PrintDefaults()
		}
	case actionInvoke:
		cmd.flags.Usage = func() {
			fmt.Fprintln(os.Stdout, "Usage: bothy invoke SERVICE FILE [options]")
			fmt.Fprintln(os.Stdout, "Send one project-relative JSON fixture to a running Compose function.")
			cmd.flags.PrintDefaults()
		}
	case actionAttach:
		cmd.flags.StringVar(&cmd.target.Context, "context", "", "trusted context matching the linked service")
		cmd.flags.StringVar(&cmd.target.Kubeconfig, "kubeconfig", "", "explicit trusted kubeconfig file")
	case actionStatus:
		cmd.flags.BoolVar(&cmd.pods, "pods", false, "show managed deployment and pod details")
		cmd.flags.BoolVar(&cmd.metrics, "metrics", false, "include service CPU and memory")
	case actionEvents:
		cmd.flags.BoolVar(&cmd.warnings, "warnings", false, "show warning events only")
	case actionLogs:
		cmd.flags.BoolVar(&cmd.follow, "follow", true, "stream live log lines")
		cmd.flags.BoolVar(&cmd.previous, "previous", false, "read logs from the previous container")
		cmd.flags.IntVar(&cmd.tail, "tail", 100, "number of recent lines, or -1 for all")
	}
}

func (cmd *invocation) validateArgs(action string, args []string) error {
	switch action {
	case actionInfra, actionSettings:
		return cmd.settingsArgs(action, args)
	case actionSkaffold:
		return cmd.skaffoldArgs(args)
	case actionTrust:
		return cmd.trustArgs(args)
	case actionPublish, actionListen, actionInvoke, actionCheck, actionStatus, actionEvents:
		return cmd.inspectionArgs(action, args)
	case actionEnable, actionDisable, actionServices, actionUse:
		return cmd.selectionArgs(action, args)
	case actionLogs, actionShell, actionRestart, actionAttach, actionDetach, actionPreview:
		if action == actionLogs && cmd.tail < -1 {
			return errors.New("--tail must be -1 or nonnegative")
		}
		if len(args) != 1 || !config.Name.MatchString(args[0]) {
			return fmt.Errorf("usage: bothy %s SERVICE", action)
		}
	case actionDev, actionDiscover:
		cmd.opt.Services = args
	case actionDB:
		if (cmd.flags.Changed("from") && cmd.db.from == "") || (cmd.flags.Changed("name") && cmd.db.name == "") {
			return errors.New("provide a non-empty snapshot or source workspace name")
		}
		if len(args) < 1 || len(args) > 2 ||
			!slices.Contains([]string{"connect", dbSeed, dbSnapshot, dbSnapshots, dbRestore}, args[0]) {
			return errors.New("usage: bothy db connect|seed|snapshot|snapshots|restore [DATABASE]")
		}
	default:
		if len(args) > 0 {
			return fmt.Errorf("unexpected argument %q", args[0])
		}
	}
	return nil
}

func (cmd *invocation) inspectionArgs(action string, args []string) error {
	switch action {
	case actionListen:
		if len(args) != 1 || args[0] == "" {
			return errors.New("usage: bothy listen SERVICE [--once]")
		}
		return nil
	case actionPublish, actionInvoke:
		if len(args) != 2 || args[0] == "" || args[1] == "" {
			return fmt.Errorf("usage: bothy %s SERVICE FILE", action)
		}
		return nil
	case actionCheck:
		if len(args) != 2 || !config.Name.MatchString(args[0]) || !config.Name.MatchString(args[1]) {
			return errors.New("usage: bothy check APP CONNECTION")
		}
		return nil
	}
	if len(args) == 0 {
		return nil
	}
	if len(args) != 1 || !config.Name.MatchString(args[0]) {
		return fmt.Errorf("usage: bothy %s [SERVICE]", action)
	}
	if cmd.pods {
		return errors.New("--pods is only available for the managed workspace")
	}
	if cmd.flags.Changed("agent") {
		return errors.New("agent mode does not support linked workload inspection")
	}
	return nil
}

func (cmd *invocation) selectionArgs(action string, args []string) error {
	switch action {
	case actionEnable, actionDisable:
		if len(args) == 0 {
			return fmt.Errorf("usage: bothy %s SERVICE…", action)
		}
	case actionServices:
		if !cmd.reset && len(args) > 0 || cmd.reset && (cmd.flags.Changed("profile") || cmd.asJSON) {
			return errors.New("usage: bothy services [--profile NAME] [--json] or bothy services --reset [SERVICE…]")
		}
	case actionUse:
		if len(args) < 2 || !slices.Contains([]string{"published", "local", defaultChoice}, args[0]) {
			return errors.New("usage: bothy use local|published|default SERVICE…")
		}
	}
	return nil
}

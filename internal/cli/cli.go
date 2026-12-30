// Package cli parses commands and dispatches them to the project and workspace packages.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"

	"github.com/spf13/pflag"

	"github.com/craigh33/bothy/deployments"
	"github.com/craigh33/bothy/internal/cli/output"
	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/deploy/helm"
	"github.com/craigh33/bothy/internal/deploy/stack"
	"github.com/craigh33/bothy/internal/project"
	"github.com/craigh33/bothy/internal/project/checkout"
	"github.com/craigh33/bothy/internal/project/config"
	"github.com/craigh33/bothy/internal/tui"
	"github.com/craigh33/bothy/internal/workspace"
	"github.com/craigh33/bothy/internal/workspace/proxy"
)

const (
	actionPublish   = "publish"
	actionListen    = "listen"
	actionInvoke    = "invoke"
	actionInfra     = "infra"
	actionSettings  = "settings"
	actionServices  = "services"
	actionEnable    = "enable"
	actionDisable   = "disable"
	actionInit      = "init"
	actionAddons    = "addons"
	actionProviders = "providers"
	actionDiscover  = "discover"
	actionTrust     = "trust"
	actionSkaffold  = "skaffold"
	actionPlan      = "plan"
	actionCheck     = "check"
	actionAttach    = "attach"
	actionDetach    = "detach"
	actionPreview   = "preview"
	actionDoctor    = "doctor"
	actionRender    = "render"
	actionUp        = "up"
	actionDev       = "dev"
	actionUse       = "use"
	actionList      = "list"
	actionProxy     = "proxy"
	actionUI        = "ui"
	actionWait      = "wait"
	actionStatus    = "status"
	actionPorts     = "ports"
	actionEvents    = "events"
	actionLogs      = "logs"
	actionShell     = "shell"
	actionRestart   = "restart"
	actionDB        = "db"
	actionDown      = "down"
	dbSeed          = "seed"
	dbSnapshot      = "snapshot"
	dbSnapshots     = "snapshots"
	dbRestore       = "restore"
	postgresService = "postgres"
	defaultChoice   = "default"
)

const usage = `Usage: bothy COMMAND [options]

  init                 Create .bothy/bothy.yaml from Dockerfiles, Compose or an image
  providers            Compare cluster runtimes and image support
  addons               List local services, providers and ports
  discover [SERVICE…]  Find sibling checkouts or clone missing ones with --clone
  trust                Review, grant or revoke local agent approval
  skaffold ACTION NAME Preview or operate an independent team pipeline
  preview SERVICE      Show a team preview link offline
  plan                 Preview the next up offline, without running tools
  doctor | render      Check dependencies or print manifests
  up                   Start a workspace
  dev [SERVICE…]       Watch local services in a workspace
  infra import FILE | undo   Review local infrastructure bindings
  settings ACTION [NAME]  Review portable settings with export, import or undo
  services             List service choices or restore defaults with --reset
  enable | disable SERVICE…  Change services in this workspace
  use MODE SERVICE…    Save local, published or default sources
  list                 Show workspace IDs, service readiness and configuration paths
  proxy                Serve opted-in HTTP projects on *.localhost
  ui                   Manage workspaces (a), services (t) and tools (:)
  wait                 Wait for deployed services and verified local forwards
  publish SERVICE FILE Send a JSON fixture to a local queue trigger
  listen SERVICE       Consume local messages, or poll once with --once
  invoke SERVICE FILE  Replay a JSON fixture against a local Compose function
  check APP CONNECTION  Check access from an application
  attach SERVICE       Verify a linked deployment with --context and --kubeconfig
  detach SERVICE       Forget a local attachment without contacting its cluster
  status [SERVICE]     Inspect the workspace or a named linked deployment
  ports                List forwards or repair them with ports --repair
  events [SERVICE]     Show workspace or linked deployment events, optionally --warnings only
  logs | shell | restart SERVICE
  db connect | seed | snapshot | snapshots | restore [DATABASE]
  down                 Stop this workspace and uninstall its Helm releases
  version              Print the version

Use -e NAME for an isolated environment or -w PROJECT[@NAME] to select a workspace.
Run bothy COMMAND --help for options.`

// App holds the dependencies shared by command invocations.
type App struct {
	Version  string
	Commands cluster.Runner
}

// Run dispatches the requested command and returns any error to the entry point.
func (app App) Run(args []string) error {
	if filepath.Base(os.Args[0]) == helm.Renderer && len(args) == 0 {
		return helm.PostRender(os.Args[0], os.Stdin, os.Stdout)
	}
	if len(args) == 0 || slices.Contains([]string{"help", "--help", "-h"}, args[0]) {
		fmt.Fprintln(os.Stdout, usage)
		return nil
	}
	action := args[0]
	args = args[1:]
	switch action {
	case "version", "--version":
		fmt.Fprintln(os.Stdout, "bothy", buildVersion(app.Version))
		return nil
	case "_workspace":
		return app.transition()
	case "_hook":
		return stack.Hook(args, os.Stdin)
	}
	cmd := invocation{commands: app.Commands}
	if err := cmd.parse(action, args); err != nil {
		if errors.Is(err, pflag.ErrHelp) {
			return nil
		}
		return err
	}
	return cmd.run(action, cmd.flags.Args())
}

func buildVersion(version string) string {
	if info, ok := debug.ReadBuildInfo(); ok && version == "dev" && info.Main.Version != "" &&
		info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return version
}

func (cmd *invocation) run(action string, args []string) error {
	if action == actionProviders {
		return output.Providers(os.Stdout, cmd.asJSON)
	}
	if action == actionAddons {
		return output.Addons(os.Stdout, cmd.asJSON, cmd.provider)
	}
	if action == actionInit {
		if cmd.flags.Changed("port") && (cmd.port < 1 || cmd.port > 65535) {
			return errors.New("port must be between 1 and 65535")
		}
		return project.Init(cmd.image, cmd.composeFile, cmd.port, cmd.addons, cmd.connect)
	}
	homePath := workspace.Home
	if cmd.offline || cmd.agent ||
		slices.Contains(
			[]string{actionInfra, actionSettings, actionPreview, actionPlan, actionTrust, actionSkaffold},
			action,
		) {
		homePath = workspace.HomePath
	}
	home, err := homePath()
	if err != nil {
		return err
	}
	if action == actionProxy {
		return proxy.Serve(home, cmd.port)
	}
	if action == actionList {
		return listWorkspaces(home, cmd.asJSON, cmd.offline, os.Stdout, os.Stderr)
	}
	return cmd.runWorkspace(home, action, args)
}

func (cmd *invocation) runWorkspace(home, action string, args []string) error {
	namespace, err := cmd.selectWorkspace(home)
	if err != nil {
		return err
	}
	if cmd.opt.File == "" {
		cmd.opt.File, err = findConfig()
		if err != nil {
			return err
		}
		if cmd.opt.File == "" {
			if action == actionUI && cmd.environment == "" {
				return tui.Run(workspace.Workspace{Home: home})
			}
			return errors.New("no bothy.yaml found, run bothy init or specify -f FILE")
		}
	}
	return cmd.open(home, namespace, action, args)
}

func (cmd *invocation) selectWorkspace(home string) (string, error) {
	var namespace string
	if cmd.flags.Changed("workspace") &&
		(cmd.selector == "" || cmd.flags.Changed("file") || cmd.flags.Changed("environment")) {
		return "", errors.New("use --workspace NAME on its own or choose --file and --environment")
	}
	if cmd.flags.Changed("environment") && cmd.environment == "" {
		return "", errors.New("provide an environment name")
	}
	if cmd.selector != "" {
		list, err := workspace.List(home)
		if err != nil {
			return "", err
		}
		selected, err := list.Select(cmd.selector)
		if err != nil {
			return "", err
		}
		cmd.opt.File, cmd.environment, namespace = selected.Path, selected.Environment, selected.Namespace
	}
	env, err := workspace.Environment(cmd.environment)
	cmd.environment = env
	return namespace, err
}

func findConfig() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		file, lookupErr := checkout.InDirectory(dir)
		if file != "" || lookupErr != nil {
			return file, lookupErr
		}
		if dir == filepath.Dir(dir) {
			return "", nil
		}
		dir = filepath.Dir(dir)
	}
}

func (cmd *invocation) open(home, namespace, action string, args []string) error {
	var err error
	cmd.opt.File, err = filepath.Abs(cmd.opt.File)
	if err != nil {
		return err
	}
	listSnapshots := action == actionDB && args[0] == dbSnapshots
	useCheckout := cmd.agent || cmd.selector == "" || (action != actionDown && action != actionDetach && !listSnapshots)
	if useCheckout {
		cmd.opt.File, err = filepath.EvalSymlinks(cmd.opt.File)
		if err != nil {
			return err
		}
	}
	switch action {
	case actionInfra:
		return cmd.infrastructure(args, os.Stdout)
	case actionSettings:
		return cmd.settings(home, namespace, args, os.Stdout)
	case actionPreview:
		return cmd.preview(args[0], os.Stdout)
	case actionTrust:
		return cmd.trust(home, namespace, args[0])
	case actionSkaffold:
		return cmd.skaffold(home, args[0], args[1])
	case actionPlan:
		return cmd.plan(home, namespace, os.Stdout)
	}
	w := workspace.Workspace{Home: home, File: cmd.opt.File}
	w.Commands = cmd.commands
	if cmd.target.Attempt != "" {
		return cmd.openAttempt(&w, action, args)
	}
	if cmd.agent {
		return cmd.openAgent(&w, namespace, action, args)
	}
	return cmd.openLocal(&w, namespace, action, args, useCheckout, listSnapshots)
}

func (cmd *invocation) openLocal(
	w *workspace.Workspace,
	namespace, action string,
	args []string,
	useCheckout, listSnapshots bool,
) (err error) {
	exclusive := cmd.repair ||
		slices.Contains([]string{actionUp, actionDev, actionUse, actionRestart, actionInvoke, actionPublish}, action)
	lock, err := w.Open(cmd.environment, namespace, exclusive)
	if err != nil {
		return err
	}
	defer func() {
		if lock != nil {
			err = errors.Join(err, lock.Close())
		}
	}()
	if w.State.Attempt.ID != "" {
		return errors.New("select this runner workspace with --attempt ID")
	}
	if useCheckout {
		if err = w.CheckCheckout(); err != nil {
			return err
		}
	}
	if action == actionDown {
		lock, err = w.LockForChange(context.Background())
		if err != nil {
			return err
		}
	}
	return cmd.execute(action, args, *w, listSnapshots)
}

func (cmd *invocation) execute(action string, args []string, w workspace.Workspace, listSnapshots bool) error {
	switch action {
	case actionListen, actionPublish:
		return cmd.queue(&w, action, args)
	case actionInvoke:
		return cmd.invoke(&w, args[0], args[1])
	case actionWait:
		return cmd.wait(w)
	case actionAttach, actionDetach, actionStatus, actionEvents:
		if len(args) == 1 {
			return cmd.linked(action, args[0], &w)
		}
	case actionLogs:
		if w.RequireManaged(args...) != nil {
			return cmd.linked(action, args[0], &w)
		}
	case actionDev:
		if err := w.RequireManaged(cmd.opt.Services...); err != nil {
			return err
		}
	case actionShell, actionRestart:
		if err := w.RequireManaged(args...); err != nil {
			return err
		}
	case actionServices, actionEnable, actionDisable:
		return cmd.services(action, args, &w)
	case actionDiscover:
		c, err := config.Read(w.File, false)
		if err != nil {
			return err
		}
		return project.Discover(w.File, c.Projects, cmd.opt.Services, cmd.clone)
	case actionUse:
		if err := w.SaveSources(args[1:], args[0]); err != nil {
			return err
		}
		fmt.Fprintln(os.Stdout, "Source selection saved for the next up or dev.")
		return nil
	case actionUI:
		return tui.Run(w)
	}
	return cmd.managed(action, args, &w, listSnapshots)
}

func (cmd *invocation) managed(action string, args []string, w *workspace.Workspace, listSnapshots bool) error {
	var cfg config.Config
	if action == actionUp {
		var err error
		cfg, err = config.Read(w.File, false)
		if err != nil {
			return err
		}
	}
	if cfg.Compose != nil || w.State.Compose != nil {
		return cmd.compose(action, w, cfg)
	}
	if err := w.SelectRuntime(cmd.target); err != nil {
		return err
	}
	if slices.Contains([]string{actionUp, actionDev, actionDoctor, actionRender}, action) {
		return cmd.launch(action, w)
	}
	if w.State.Namespace != w.Namespace {
		return errors.New("start this workspace with bothy up first")
	}
	if !listSnapshots && (action != actionPorts || !cmd.asJSON || cmd.repair) {
		if err := w.Bind(); err != nil {
			return err
		}
	}
	if cmd.repair {
		if err := w.Repair(); err != nil {
			return err
		}
	}
	return cmd.operate(action, args, w)
}

func (cmd *invocation) operate(action string, args []string, w *workspace.Workspace) error {
	if action == actionPorts && cmd.asJSON {
		ports := map[string]string{}
		for key, b := range w.State.Ports {
			ports[key] = fmt.Sprintf("127.0.0.1:%d", b.Local)
		}
		return json.NewEncoder(os.Stdout).Encode(ports)
	}
	if action == actionDB {
		return cmd.db.run(w, args)
	}
	switch action {
	case actionCheck:
		return cmd.check(w, args[0], args[1])
	case actionLogs:
		opts := []string{actionLogs, fmt.Sprintf("--tail=%d", cmd.tail)}
		if cmd.previous {
			opts = append(opts, "--previous")
		} else if cmd.follow {
			opts = append(opts, "--follow")
		}
		name := args[0]
		if r, ok := w.State.Releases[name]; ok {
			name = r.Deployment
		}
		return w.Commands.Run(w.Kube(append(opts, "deployment/"+name)...))
	case actionEvents:
		opts := []string{"get", actionEvents, "--sort-by=.metadata.creationTimestamp"}
		if cmd.warnings {
			opts = append(opts, "--field-selector=type=Warning")
		}
		return w.Commands.Run(w.Kube(opts...))
	case actionStatus:
		return printStatus(w, cmd.pods, cmd.metrics, cmd.asJSON)
	}
	return w.Operate(action, args)
}

func (cmd *invocation) launch(action string, w *workspace.Workspace) error {
	root, err := deployments.Install(w.Home)
	if err != nil {
		return err
	}
	w.Root = root
	return w.Launch(action, cmd.opt, cmd.watchConfig)
}

// Package cli parses commands and dispatches them to the project and workspace packages.
package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"slices"

	"github.com/spf13/pflag"

	"github.com/craigh33/bothy/deployments"
	"github.com/craigh33/bothy/internal/checkout"
	"github.com/craigh33/bothy/internal/command"
	"github.com/craigh33/bothy/internal/config"
	"github.com/craigh33/bothy/internal/project"
	"github.com/craigh33/bothy/internal/proxy"
	"github.com/craigh33/bothy/internal/stack"
	"github.com/craigh33/bothy/internal/store"
	"github.com/craigh33/bothy/internal/tui"
	"github.com/craigh33/bothy/internal/workspace"
)

const usage = `Usage: bothy COMMAND [options]

  init                 Create bothy.yaml from Dockerfiles, Compose or an image
  addons               List built-in service ports and credential secrets
  discover [SERVICE…]  Find sibling checkouts or clone missing ones with --clone
  doctor | render      Check dependencies or print manifests
  up | dev [SERVICE…]  Start a workspace or watch local services
  use MODE SERVICE…    Save local, published or default sources
  list                 Show workspace IDs, service readiness and configuration paths
  proxy                Serve opted-in HTTP projects on *.localhost
  ui | status | ports  Inspect a workspace or repair forwards with ports --repair
  events               Show recent workspace events, optionally --warnings only
  logs | shell | restart SERVICE
  db connect | seed | snapshot | snapshots | restore [DATABASE]
  down                 Stop this workspace.Workspace, keeping volumes and secrets
  version              Print the version

Use -e NAME for an isolated environment or -w PROJECT[@NAME] to select a workspace.
Run bothy COMMAND --help for options.`

// Run dispatches the requested command and returns any error to the entry point.
func Run(args []string, version string) (err error) {
	if len(args) == 0 || slices.Contains([]string{"help", "--help", "-h"}, args[0]) {
		fmt.Println(usage)
		return nil
	}
	action := args[0]
	args = args[1:]
	switch action {
	case "version", "--version":
		if info, ok := debug.ReadBuildInfo(); ok && version == "dev" && info.Main.Version != "" &&
			info.Main.Version != "(devel)" {
			version = info.Main.Version
		}
		fmt.Println("bothy", version)
		return nil
	case "_hook":
		return stack.Hook(args, os.Stdin)
	case "_make":
		return checkout.Run(args)
	}
	var cmd invocation
	if err := cmd.parse(action, args); err != nil {
		if errors.Is(err, pflag.ErrHelp) {
			return nil
		}
		return err
	}
	args = cmd.flags.Args()
	if action == "addons" {
		return listAddons(cmd.asJSON)
	}
	if action == "init" {
		if cmd.flags.Changed("port") && (cmd.port < 1 || cmd.port > 65535) {
			return errors.New("port must be between 1 and 65535")
		}
		return project.Init(cmd.image, cmd.composeFile, cmd.port, cmd.addons, cmd.connect)
	}
	home, err := workspace.Home()
	if err != nil {
		return err
	}
	if action == "proxy" {
		return proxy.Serve(home, cmd.port)
	}
	var selected workspace.State
	if cmd.flags.Changed("workspace") &&
		(cmd.selector == "" || cmd.flags.Changed("file") || cmd.flags.Changed("environment")) {
		return errors.New("use --workspace NAME on its own or choose --file and --environment")
	}
	if cmd.flags.Changed("environment") && cmd.environment == "" {
		return errors.New("provide an environment name")
	}
	if action == "list" || cmd.selector != "" {
		states, err := workspace.List(home)
		if err != nil {
			return err
		}
		if action == "list" {
			return listWorkspaces(home, states, cmd.asJSON)
		}
		selected, err = workspace.Select(states, cmd.selector)
		if err != nil {
			return err
		}
		cmd.opt.File, cmd.environment = selected.Path, selected.Environment
	}
	if cmd.environment == "default" {
		cmd.environment = ""
	}
	if cmd.environment != "" &&
		(!config.Slug.MatchString(cmd.environment) || regexp.MustCompile("^[a-f0-9]{12}$").MatchString(cmd.environment)) {
		return errors.New(
			"choose an environment name up to 40 characters starting with a lowercase letter, using lowercase letters, digits and hyphens, distinct from a workspace ID",
		)
	}
	if cmd.opt.File == "" {
		dir, err := os.Getwd()
		if err != nil {
			return err
		}
		for {
			file := filepath.Join(dir, "bothy.yaml")
			if info, e := os.Stat(file); e == nil && info.Mode().IsRegular() {
				cmd.opt.File = file
				break
			}
			if dir == filepath.Dir(dir) {
				if action == "ui" && cmd.environment == "" {
					return tui.Run(workspace.Workspace{Home: home})
				}
				return errors.New("no bothy.yaml found, run bothy init or specify -f FILE")
			}
			dir = filepath.Dir(dir)
		}
	}
	cmd.opt.File, err = filepath.Abs(cmd.opt.File)
	if err != nil {
		return err
	}
	listSnapshots := action == "db" && args[0] == "snapshots"
	if cmd.selector == "" || (action != "down" && !listSnapshots) {
		cmd.opt.File, err = filepath.EvalSymlinks(cmd.opt.File)
		if err != nil {
			return err
		}
	}
	w := workspace.Workspace{Home: home, File: cmd.opt.File}
	exclusive := cmd.repair || slices.Contains([]string{"up", "dev", "use", "restart", "down"}, action)
	lock, err := w.Open(cmd.environment, selected.Namespace, exclusive)
	if err != nil {
		return err
	}
	if lock != nil {
		defer func() { err = errors.Join(err, lock.Close()) }()
	}
	return cmd.execute(action, args, w, listSnapshots)
}

func (cmd *invocation) execute(action string, args []string, w workspace.Workspace, listSnapshots bool) error {
	var err error
	if action == "use" || action == "discover" {
		c, err := config.Read(w.File, false)
		if err != nil {
			return err
		}
		if action == "discover" {
			return project.Discover(w.File, c.Projects, cmd.opt.Services, cmd.clone)
		}
		if w.State.Sources == nil {
			w.State.Sources = map[string]string{}
		}
		for _, name := range args[1:] {
			if c.Projects[name] == nil {
				return fmt.Errorf("unknown service %s", name)
			}
			if args[0] == "default" {
				delete(w.State.Sources, name)
			} else {
				w.State.Sources[name] = args[0]
			}
		}
		if err = store.Save(w.StatePath, w.State); err != nil {
			return err
		}
		fmt.Println("Source selection saved for the next up or dev.")
		return nil
	}
	if err := w.SelectRuntime(cmd.backend, cmd.cluster); err != nil {
		return err
	}
	if slices.Contains([]string{"up", "dev", "doctor", "render"}, action) {
		cmd.opt.Sources = w.State.Sources
		cfg, err := config.Read(cmd.opt.File, false)
		if err != nil {
			return err
		}
		if err = cfg.Resolve(cmd.opt); err != nil {
			return err
		}
		if w.Root, err = deployments.Install(w.Home); err != nil {
			return err
		}
		return w.Launch(action, cfg)
	}
	if w.State.Namespace != w.Namespace {
		if action == "ui" && cmd.selector == "" && cmd.environment == "" && !cmd.flags.Changed("file") {
			return tui.Run(workspace.Workspace{Home: w.Home})
		}
		return errors.New("start this workspace with bothy up first")
	}
	if !listSnapshots && (action != "ports" || !cmd.asJSON || cmd.repair) {
		if err = w.Bind(); err != nil {
			return err
		}
	}
	if cmd.repair {
		if err = w.Repair(); err != nil {
			return err
		}
	}
	if action == "ports" && cmd.asJSON {
		ports := map[string]string{}
		for key, b := range w.State.Ports {
			ports[key] = fmt.Sprintf("127.0.0.1:%d", b.Local)
		}
		return json.NewEncoder(os.Stdout).Encode(ports)
	}
	if action == "db" {
		return cmd.db.run(&w, args)
	}
	switch action {
	case "logs":
		opts := []string{"logs", fmt.Sprintf("--tail=%d", cmd.tail)}
		if cmd.previous {
			opts = append(opts, "--previous")
		} else if cmd.follow {
			opts = append(opts, "--follow")
		}
		name := args[0]
		if r, ok := w.State.Releases[name]; ok {
			name = r.Deployment
		}
		return command.Run(w.Kube(append(opts, "deployment/"+name)...))
	case "ui":
		return tui.Run(w)
	case "events":
		opts := []string{"get", "events", "--sort-by=.metadata.creationTimestamp"}
		if cmd.warnings {
			opts = append(opts, "--field-selector=type=Warning")
		}
		return command.Run(w.Kube(opts...))
	case "status":
		return printStatus(&w, cmd.pods, cmd.metrics, cmd.asJSON)
	}
	return w.Operate(action, args)
}

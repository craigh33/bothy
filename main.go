// Bothy runs local development stacks from project checkouts.
package main

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/craigh33/bothy/internal/stack"
	"github.com/spf13/pflag"
)

//go:embed assets deployments/k8s/base deployments/k8s/overlays/local skaffold.yaml
var assets embed.FS
var version = "dev"

func main() {
	syscall.Umask(0077)
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "bothy:", err)
		os.Exit(1)
	}
}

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
  down                 Stop this workspace, keeping volumes and secrets
  version              Print the version

Use -e NAME for an isolated environment or -w PROJECT[@NAME] to select a workspace.
Run bothy COMMAND --help for options.`

func run(args []string) error {
	if len(args) == 0 || slices.Contains([]string{"help", "--help", "-h"}, args[0]) {
		fmt.Println(usage)
		return nil
	}
	action := args[0]
	args = args[1:]
	switch action {
	case "version", "--version":
		if info, ok := debug.ReadBuildInfo(); ok && version == "dev" && info.Main.Version != "" && info.Main.Version != "(devel)" {
			version = info.Main.Version
		}
		fmt.Println("bothy", version)
		return nil
	case "_hook":
		return stack.Hook(args, os.Stdin)
	case "_make":
		return checkout(args)
	}
	var opt stack.Options
	var addons, connect []string
	var image, composeFile, backend, cluster string
	var db databaseCommand
	var port, tail int
	var previous, follow, warnings, pods, metrics bool
	var clone, asJSON, repair bool
	var selector, environment string
	flags := pflag.NewFlagSet("bothy "+action, pflag.ContinueOnError)
	flags.Usage = func() { fmt.Println("Usage: bothy " + action + " [options]"); flags.PrintDefaults() }
	if !slices.Contains([]string{"init", "list", "proxy", "addons"}, action) {
		flags.StringVarP(&opt.File, "file", "f", "", "path to bothy.yaml")
		flags.StringVarP(&selector, "workspace", "w", "", "project[@environment] or ID from bothy list")
		flags.StringVarP(&environment, "environment", "e", "", "isolated environment for this config")
	}
	if slices.Contains([]string{"list", "ports", "addons", "status"}, action) {
		flags.BoolVar(&asJSON, "json", false, "machine-readable output")
	}
	switch action {
	case "status":
		flags.BoolVar(&pods, "pods", false, "show Kubernetes deployment and pod details")
		flags.BoolVar(&metrics, "metrics", false, "include service CPU and memory from local node summaries")
	case "events":
		flags.BoolVar(&warnings, "warnings", false, "show warning events only")
	case "logs":
		flags.BoolVar(&follow, "follow", true, "stream live log lines")
		flags.BoolVar(&previous, "previous", false, "read logs from the previous container")
		flags.IntVar(&tail, "tail", 100, "number of recent lines, or -1 for all")
	case "ports":
		flags.BoolVar(&repair, "repair", false, "reconnect missing forwards without redeploying")
	case "proxy":
		flags.IntVar(&port, "port", 8888, "loopback HTTP port")
	case "discover":
		flags.BoolVar(&clone, "clone", false, "clone missing sibling repos from trusted configuration")
	case "init":
		flags.StringSliceVar(&addons, "addons", nil, "start comma-separated services from bothy addons")
		flags.StringSliceVar(&connect, "connect", nil, "start services and supply their connection settings to one project")
		flags.StringVar(&image, "image", "", "published image")
		flags.StringVar(&composeFile, "compose", "", "import a Compose file")
		flags.IntVar(&port, "port", 0, "container TCP port")
	case "up", "dev", "render", "doctor":
		flags.StringVar(&backend, "runtime", "", "kind or apple")
		flags.StringVar(&cluster, "cluster", "", "dedicated cluster name")
		flags.StringVar(&opt.Profile, "profile", "", "select a group of projects")
		flags.BoolVar(&opt.Published, "published", false, "use published images")
	case "db":
		flags.StringVar(&db.service, "service", "postgres", "postgres, postgis or mysql (connect only)")
		flags.StringVar(&db.input, "input", "", "SQL seed file or snapshot to restore")
		flags.StringVar(&db.output, "output", "", "new snapshot path")
		flags.StringVar(&db.name, "name", "", "snapshot name in this workspace")
		flags.StringVar(&db.from, "from", "", "source workspace for a named restore")
		flags.BoolVar(&db.asJSON, "json", false, "list saved snapshots as JSON")
		flags.BoolVar(&db.replace, "replace", false, "replace archived objects in the local database")
	case "addons", "ui", "list", "shell", "restart", "use", "down":
	default:
		return fmt.Errorf("unknown command %q, run bothy --help", action)
	}
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, pflag.ErrHelp) {
			return nil
		}
		return err
	}
	args = flags.Args()
	switch action {
	case "logs", "shell", "restart":
		if action == "logs" && tail < -1 {
			return errors.New("--tail must be -1 or nonnegative")
		}
		if len(args) != 1 || !stack.Name.MatchString(args[0]) {
			return fmt.Errorf("usage: bothy %s SERVICE", action)
		}
	case "dev", "discover":
		opt.Services = args
	case "use":
		if len(args) < 2 || !slices.Contains([]string{"published", "local", "default"}, args[0]) {
			return errors.New("usage: bothy use local|published|default SERVICE…")
		}
	case "db":
		if (flags.Changed("from") && db.from == "") || (flags.Changed("name") && db.name == "") {
			return errors.New("provide a non-empty snapshot or source workspace name")
		}
		if len(args) < 1 || len(args) > 2 || !slices.Contains([]string{"connect", "seed", "snapshot", "snapshots", "restore"}, args[0]) {
			return errors.New("usage: bothy db connect|seed|snapshot|snapshots|restore [DATABASE]")
		}
	default:
		if len(args) > 0 {
			return fmt.Errorf("unexpected argument %q", args[0])
		}
	}
	if action == "addons" {
		if asJSON {
			return json.NewEncoder(os.Stdout).Encode(stack.Services)
		}
		table := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(table, "ADD-ON\tSERVICE PORTS\tHOST PORTS\tSECRET\tDESCRIPTION")
		for _, name := range slices.Sorted(maps.Keys(stack.Services)) {
			service := stack.Services[name]
			var ports, local []string
			for _, p := range service.Ports {
				ports = append(ports, strconv.Itoa(p.Port))
				if p.Local != 0 {
					local = append(local, strconv.Itoa(p.Local))
				}
			}
			fmt.Fprintf(table, "%s\t%s\t%s\t%s\t%s\n", name, strings.Join(ports, ", "), strings.Join(local, ", "), service.Secret, service.Description)
		}
		return table.Flush()
	}
	if action == "init" {
		if flags.Changed("port") && (port < 1 || port > 65535) {
			return errors.New("port must be between 1 and 65535")
		}
		return initialize(image, composeFile, port, addons, connect)
	}
	home := os.Getenv("BOTHY_HOME")
	if home == "" {
		dir, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		home = filepath.Join(dir, ".local/share/bothy")
	}
	home, err := filepath.Abs(home)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(home, 0700); err != nil {
		return err
	}
	home, err = filepath.EvalSymlinks(home)
	if err != nil {
		return err
	}
	if action == "proxy" {
		return serveProxy(home, port)
	}
	var selected state
	if flags.Changed("workspace") && (selector == "" || flags.Changed("file") || flags.Changed("environment")) {
		return errors.New("use --workspace NAME on its own or choose --file and --environment")
	}
	if flags.Changed("environment") && environment == "" {
		return errors.New("provide an environment name")
	}
	if action == "list" || selector != "" {
		states, err := workspaces(home)
		if err != nil {
			return err
		}
		if action == "list" {
			return listWorkspaces(home, states, asJSON)
		}
		selected, err = selectWorkspace(states, selector)
		if err != nil {
			return err
		}
		opt.File, environment = selected.Path, selected.Environment
	}
	if environment == "default" {
		environment = ""
	}
	if environment != "" && (!stack.Slug.MatchString(environment) || regexp.MustCompile("^[a-f0-9]{12}$").MatchString(environment)) {
		return errors.New("choose an environment name up to 40 characters starting with a lowercase letter, using lowercase letters, digits and hyphens, distinct from a workspace ID")
	}
	if opt.File == "" {
		dir, err := os.Getwd()
		if err != nil {
			return err
		}
		for {
			file := filepath.Join(dir, "bothy.yaml")
			if info, e := os.Stat(file); e == nil && info.Mode().IsRegular() {
				opt.File = file
				break
			}
			if dir == filepath.Dir(dir) {
				if action == "ui" && environment == "" {
					return (&workspace{home: home}).dashboard()
				}
				return errors.New("no bothy.yaml found, run bothy init or specify -f FILE")
			}
			dir = filepath.Dir(dir)
		}
	}
	opt.File, err = filepath.Abs(opt.File)
	if err != nil {
		return err
	}
	listSnapshots := action == "db" && args[0] == "snapshots"
	if selector == "" || (action != "down" && !listSnapshots) {
		opt.File, err = filepath.EvalSymlinks(opt.File)
		if err != nil {
			return err
		}
	}
	w := workspace{home: home, file: opt.File}
	identity := w.file
	if environment != "" {
		identity += "\x00" + environment
	}
	w.Owner = fmt.Sprintf("%x", sha256.Sum256([]byte(identity)))[:12]
	if selector != "" && selected.Namespace != "bothy-"+w.Owner {
		return errors.New("workspace identity changed, run bothy list")
	}
	w.dir = filepath.Join(home, "stacks", w.Owner)
	if err = os.MkdirAll(w.dir, 0700); err != nil {
		return err
	}
	if repair || slices.Contains([]string{"up", "dev", "use", "restart", "down"}, action) {
		lock, err := stack.Lock(filepath.Join(w.dir, "launch.lock"), true)
		if err != nil {
			return fmt.Errorf("stop the current launch or watch first: %w", err)
		}
		defer lock.Close()
	}
	w.path = filepath.Join(w.dir, "state.json")
	if data, e := os.ReadFile(w.path); e == nil {
		if err = json.Unmarshal(data, &w.state); err != nil {
			return err
		}
	} else if !errors.Is(e, os.ErrNotExist) {
		return e
	}
	w.state.Environment = environment
	if action == "use" || action == "discover" {
		c, err := stack.Read(w.file, false)
		if err != nil {
			return err
		}
		if action == "discover" {
			return discover(w.file, c.Projects, opt.Services, clone)
		}
		if w.state.Sources == nil {
			w.state.Sources = map[string]string{}
		}
		for _, name := range args[1:] {
			if c.Projects[name] == nil {
				return fmt.Errorf("unknown service %s", name)
			}
			if args[0] == "default" {
				delete(w.state.Sources, name)
			} else {
				w.state.Sources[name] = args[0]
			}
		}
		if err = stack.Save(w.path, w.state); err != nil {
			return err
		}
		fmt.Println("Source selection saved for the next up or dev.")
		return nil
	}
	w.Backend = backend
	if w.Backend == "" {
		w.Backend = w.state.Runtime
	}
	if w.Backend == "" {
		w.Backend = "kind"
		if runtime.GOOS == "darwin" && exec.Command("container", "cluster", "list", "--quiet").Run() == nil {
			w.Backend = "apple"
		}
	}
	w.Cluster = w.state.Cluster
	if w.Cluster == "" {
		w.Cluster = "bothy-local"
	}
	if cluster != "" {
		if !stack.Slug.MatchString(cluster) {
			return errors.New("invalid cluster name")
		}
		w.Cluster = "bothy-" + cluster
	}
	w.Namespace = "bothy-" + w.Owner
	w.Dir = filepath.Join(home, "clusters")
	if slices.Contains([]string{"up", "dev", "doctor", "render"}, action) {
		opt.Sources = w.state.Sources
		cfg, err := stack.Read(opt.File, false)
		if err != nil {
			return err
		}
		if err = cfg.Resolve(opt); err != nil {
			return err
		}
		if err = w.install(); err != nil {
			return err
		}
		return w.launch(action, cfg)
	}
	if w.state.Namespace != w.Namespace {
		if action == "ui" && selector == "" && environment == "" && !flags.Changed("file") {
			return (&workspace{home: home}).dashboard()
		}
		return errors.New("start this workspace with bothy up first")
	}
	if !listSnapshots && (action != "ports" || !asJSON || repair) {
		if err = w.Bind(); err != nil {
			return err
		}
	}
	if repair {
		if err = w.repair(); err != nil {
			return err
		}
	}
	if action == "ports" && asJSON {
		ports := map[string]string{}
		for key, b := range w.state.Ports {
			ports[key] = fmt.Sprintf("127.0.0.1:%d", b.Local)
		}
		return json.NewEncoder(os.Stdout).Encode(ports)
	}
	if action == "db" {
		return db.run(&w, args)
	}
	switch action {
	case "logs":
		opts := []string{"logs", fmt.Sprintf("--tail=%d", tail)}
		if previous {
			opts = append(opts, "--previous")
		} else if follow {
			opts = append(opts, "--follow")
		}
		name := args[0]
		if r, ok := w.state.Releases[name]; ok {
			name = r.Deployment
		}
		return stack.Run(w.Kube(append(opts, "deployment/"+name)...))
	case "events":
		opts := []string{"get", "events", "--sort-by=.metadata.creationTimestamp"}
		if warnings {
			opts = append(opts, "--field-selector=type=Warning")
		}
		return stack.Run(w.Kube(opts...))
	case "status":
		if pods {
			if asJSON || metrics {
				return errors.New("use --pods separately from --json and --metrics")
			}
			if err := stack.Run(w.Kube("get", "deployments,pods")); err != nil {
				return err
			}
			printPorts(w.state.Ports)
			return nil
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		rows, err := w.services(ctx)
		if err == nil && metrics {
			err = w.measure(ctx, rows)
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
		fmt.Fprint(table, "SERVICE\tSOURCE\tREADY\tRESTARTS\tSTATUS\tHOST PORTS")
		if metrics {
			fmt.Fprint(table, "\tCPU (m)\tRAM (MiB)")
		}
		fmt.Fprintln(table)
		for _, row := range rows {
			fmt.Fprintf(table, "%s\t%s\t%d/%d\t%d\t%s\t%s", row.Name, row.Source, row.Ready, row.Desired, row.Restarts, row.Status, strings.Join(row.Ports, ", "))
			if metrics {
				if row.Usage == nil {
					fmt.Fprint(table, "\t-\t-")
				} else {
					fmt.Fprintf(table, "\t%.1f\t%.1f", row.Usage.CPU, float64(row.Usage.Memory)/(1<<20))
				}
			}
			fmt.Fprintln(table)
		}
		return table.Flush()
	}
	return w.operate(action, args)
}

func (w *workspace) install() error {
	h := sha256.New()
	if err := fs.WalkDir(assets, ".", func(path string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		b, err := assets.ReadFile(path)
		if err != nil {
			return err
		}
		fmt.Fprintf(h, "%s%x", path, sha256.Sum256(b))
		return nil
	}); err != nil {
		return err
	}
	w.Root = filepath.Join(w.home, fmt.Sprintf("assets-%x", h.Sum(nil)[:10]))
	if _, err := os.Stat(w.Root); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	dir, err := os.MkdirTemp(w.home, ".assets-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if err = os.CopyFS(dir, assets); err != nil {
		return err
	}
	if err = os.Rename(dir, w.Root); err != nil {
		if _, e := os.Stat(w.Root); e != nil {
			return err
		}
	}
	return nil
}

func checkout(args []string) error {
	if len(args) != 1 {
		return errors.New("expected a Make target")
	}
	action := args[0]
	root, err := os.Getwd()
	if err != nil {
		return err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return err
	}
	s := stack.Stack{Root: root, Dir: filepath.Join(root, ".bothy"), Backend: "kind", Cluster: "bothy", Namespace: "bothy"}
	if b, e := os.ReadFile(filepath.Join(s.Dir, "cluster")); e == nil {
		if _, err = fmt.Sscan(string(b), &s.Backend, &s.Cluster); err != nil {
			return err
		}
	} else if !errors.Is(e, os.ErrNotExist) {
		return e
	}
	if v := os.Getenv("CLUSTER"); v != "" {
		s.Backend = v
	}
	if v := os.Getenv("CLUSTER_NAME"); v != "" {
		s.Cluster = v
	}
	if v := os.Getenv("K8S_NAMESPACE"); v != "" {
		s.Namespace = v
	}
	overlays := filepath.Join(root, "deployments/k8s/overlays")
	s.Out = filepath.Join(overlays, ".local-dev")
	if action != "dev-config" && action != "dev-prepare" {
		s.Out, err = os.MkdirTemp(overlays, ".bothy-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(s.Out)
	}
	if err = s.Bind(); err != nil {
		return err
	}
	switch action {
	case "delete-cluster":
		return s.Delete()
	case "disk-usage":
		s.DiskUsage()
		return nil
	}
	file := os.Getenv("DEV_CONFIG")
	if file == "" {
		file = "dev.yaml"
	}
	if _, err = os.Stat(file); file == "dev.yaml" && errors.Is(err, os.ErrNotExist) {
		b, err := os.ReadFile("dev.yaml.example")
		if err != nil {
			return err
		}
		if err = os.WriteFile(file, b, 0600); err != nil {
			return err
		}
	}
	c, err := stack.Read(file, true)
	if err != nil {
		return err
	}
	opt := stack.Options{Checkout: true, File: file}
	for _, flag := range strings.Fields(os.Getenv("DEV_FLAGS")) {
		if flag != "--published" {
			return fmt.Errorf("unknown DEV_FLAGS option %s", flag)
		}
		opt.Published = true
	}
	if err = c.Resolve(opt); err != nil {
		return err
	}
	if err = s.Configure(c, action == "dev" || action == "run", nil); err != nil {
		return err
	}
	switch action {
	case "dev-config":
		return nil
	case "setup":
		return s.Setup()
	case "render", "build":
		return s.Skaffold(action)
	case "dev", "run", "dev-prepare":
		if err = s.Reclaim(); err != nil {
			return err
		}
		if err = s.Prepare(); err != nil || action == "dev-prepare" {
			return err
		}
		return s.Skaffold(action)
	default:
		return s.Addon(action)
	}
}

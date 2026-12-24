// Bothy runs local development stacks from project checkouts.
package main

import (
	"crypto/sha256"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"syscall"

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
  discover [SERVICE…]  Find sibling checkouts or clone missing ones with --clone
  doctor | render      Check dependencies or print manifests
  up | dev [SERVICE…]  Start a workspace or watch local services
  use MODE SERVICE…    Save local, published or default sources
  list                 Show workspace IDs, service readiness and configuration paths
  proxy                Serve opted-in HTTP projects on *.localhost
  ui | status | ports  Inspect a workspace
  logs | shell | restart SERVICE
  db connect | snapshot | restore [DATABASE]
  down                 Stop this workspace, keeping volumes and secrets
  version              Print the version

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
	var image, composeFile, backend, cluster, input, output string
	var port int
	var replace, clone, asJSON bool
	var selector string
	flags := pflag.NewFlagSet("bothy "+action, pflag.ContinueOnError)
	flags.Usage = func() { fmt.Println("Usage: bothy " + action + " [options]"); flags.PrintDefaults() }
	if action != "init" && action != "list" && action != "proxy" {
		flags.StringVarP(&opt.File, "file", "f", "", "path to bothy.yaml")
		flags.StringVarP(&selector, "workspace", "w", "", "workspace name or ID from bothy list")
	}
	if action == "list" || action == "ports" {
		flags.BoolVar(&asJSON, "json", false, "machine-readable output")
	}
	switch action {
	case "proxy":
		flags.IntVar(&port, "port", 8888, "loopback HTTP port")
	case "discover":
		flags.BoolVar(&clone, "clone", false, "clone missing sibling repos from trusted configuration")
	case "init":
		flags.StringVar(&image, "image", "", "published image")
		flags.StringVar(&composeFile, "compose", "", "import a Compose file")
		flags.IntVar(&port, "port", 0, "container TCP port")
	case "up", "dev", "render", "doctor":
		flags.StringVar(&backend, "runtime", "", "kind or apple")
		flags.StringVar(&cluster, "cluster", "", "dedicated cluster name")
		flags.StringVar(&opt.Profile, "profile", "", "select a group of projects")
		flags.BoolVar(&opt.Published, "published", false, "use published images")
	case "db":
		flags.StringVar(&input, "input", "", "snapshot to restore")
		flags.StringVar(&output, "output", "", "new snapshot path")
		flags.BoolVar(&replace, "replace", false, "replace archived objects in the local database")
	case "status", "ui", "list", "logs", "shell", "restart", "ports", "use", "down":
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
		if len(args) < 1 || len(args) > 2 || !slices.Contains([]string{"connect", "snapshot", "restore"}, args[0]) {
			return errors.New("usage: bothy db connect|snapshot|restore [DATABASE]")
		}
	default:
		if len(args) > 0 {
			return fmt.Errorf("unexpected argument %q", args[0])
		}
	}
	if action == "init" {
		if flags.Changed("port") && (port < 1 || port > 65535) {
			return errors.New("port must be between 1 and 65535")
		}
		return initialize(image, composeFile, port)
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
	if action == "list" || selector != "" {
		if selector != "" && opt.File != "" {
			return errors.New("choose --workspace or --file")
		}
		states, err := workspaces(home)
		if err != nil {
			return err
		}
		if action == "list" {
			return listWorkspaces(home, states, asJSON)
		}
		opt.File, err = selectWorkspace(states, selector)
		if err != nil {
			return err
		}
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
				return errors.New("no bothy.yaml found, run bothy init or specify -f FILE")
			}
			dir = filepath.Dir(dir)
		}
	}
	opt.File, err = filepath.Abs(opt.File)
	if err != nil {
		return err
	}
	opt.File, err = filepath.EvalSymlinks(opt.File)
	if err != nil {
		return err
	}
	w := workspace{home: home, file: opt.File}
	w.Owner = fmt.Sprintf("%x", sha256.Sum256([]byte(w.file)))[:12]
	w.dir = filepath.Join(home, "stacks", w.Owner)
	if err = os.MkdirAll(w.dir, 0700); err != nil {
		return err
	}
	if slices.Contains([]string{"up", "dev", "use", "restart", "down"}, action) {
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
		return errors.New("start this workspace with bothy up first")
	}
	if action == "ports" && asJSON {
		ports := map[string]string{}
		for key, b := range w.state.Ports {
			ports[key] = fmt.Sprintf("127.0.0.1:%d", b.Local)
		}
		return json.NewEncoder(os.Stdout).Encode(ports)
	}
	if err = w.Bind(); err != nil {
		return err
	}
	if action == "db" {
		db := "postgres"
		if len(args) == 2 {
			db = args[1]
		}
		return w.Database(args[0], db, input, output, replace)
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

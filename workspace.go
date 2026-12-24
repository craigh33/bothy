package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/craigh33/bothy/internal/stack"
)

type binding struct {
	Service    string `json:"service,omitempty"`
	Local      int    `json:"local"`
	Requested  int    `json:"requested"`
	PID        int    `json:"pid,omitempty"`
	Advertised bool   `json:"advertised,omitempty"`
}
type state struct {
	Releases    map[string]stack.Release `json:"releases,omitempty"`
	Environment string                   `json:"environment,omitempty"`
	HTTP        map[string]int           `json:"http,omitempty"`
	Name        string                   `json:"name"`
	Path        string                   `json:"path"`
	Namespace   string                   `json:"namespace"`
	Runtime     string                   `json:"runtime"`
	Cluster     string                   `json:"cluster"`
	Phase       string                   `json:"phase"`
	Ports       map[string]binding       `json:"ports"`
	Projects    []string                 `json:"projects"`
	Builds      []string                 `json:"builds"`
	Selected    []string                 `json:"selected"`
	Sources     map[string]string        `json:"sources"`
}

func (s state) String() string {
	if s.Environment == "" {
		return s.Name
	}
	return s.Name + "@" + s.Environment
}

type workspace struct {
	stack.Stack
	home, file, dir, path string
	state                 state
	ports                 map[string]binding
	reserved              map[int]bool
}

func workspaces(home string) ([]state, error) {
	files, err := filepath.Glob(filepath.Join(home, "stacks", "*", "state.json"))
	if err != nil {
		return nil, err
	}
	var list []state
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		var st state
		if err = json.Unmarshal(data, &st); err != nil {
			return nil, err
		}
		list = append(list, st)
	}
	return list, nil
}

func (w *workspace) forwardCommand(key string, b binding) *exec.Cmd {
	name, port, _ := strings.Cut(key, ":")
	if b.Service != "" {
		name = b.Service
	}
	return w.Kube("port-forward", "--address=127.0.0.1", "service/"+name, fmt.Sprintf("%d:%s", b.Local, port))
}

func (w *workspace) owns(key string, b binding) bool {
	if b.PID <= 0 {
		return false
	}
	cmd, err := exec.Command("ps", "-ww", "-p", strconv.Itoa(b.PID), "-o", "command=").Output()
	if err != nil {
		return false
	}
	actual := strings.TrimSpace(string(cmd))
	want := strings.Join(w.forwardCommand(key, b).Args, " ")
	return actual == want || strings.HasSuffix(actual, "/"+want)
}

func (w *workspace) reservePorts() error {
	list, err := workspaces(w.home)
	if err != nil {
		return err
	}
	for _, st := range list {
		if st.Namespace != w.Namespace && slices.Contains([]string{"starting", "running", "watching"}, st.Phase) {
			for _, b := range st.Ports {
				w.reserved[b.Local] = true
			}
		}
	}
	return nil
}

func (w *workspace) repair() error {
	if w.state.Phase != "running" {
		return errors.New("port repair requires a workspace started with bothy up")
	}
	if err := w.Verify(); err != nil {
		return err
	}
	setup, err := stack.Lock(filepath.Join(w.home, "setup.lock"), false)
	if err != nil {
		return err
	}
	defer setup.Close()
	w.ports = map[string]binding{}
	w.reserved = map[int]bool{}
	if err = w.reservePorts(); err != nil {
		return err
	}
	for _, key := range slices.Sorted(maps.Keys(w.state.Ports)) {
		b := w.state.Ports[key]
		if w.owns(key, b) {
			continue
		}
		name, raw, _ := strings.Cut(key, ":")
		port, err := strconv.Atoi(raw)
		if err != nil || port < 1 || port > 65535 || !stack.Name.MatchString(name) {
			return fmt.Errorf("invalid saved service port %q", key)
		}
		local, err := w.allocate(name, port, b.Requested)
		if err != nil {
			return err
		}
		if b.Advertised {
			if local != b.Local {
				return fmt.Errorf("%s advertises port %d, run bothy up to change it", name, b.Local)
			}
			w.ports[key] = b
		} else if b.Service != "" {
			replacement := w.ports[key]
			replacement.Service = b.Service
			w.ports[key] = replacement
		}
	}
	if len(w.ports) == 0 {
		return nil
	}
	return w.forward(w.ports)
}

func (w *workspace) allocate(name string, port, preferred int) (int, error) {
	key := fmt.Sprintf("%s:%d", name, port)
	if _, ok := w.ports[key]; ok {
		return 0, fmt.Errorf("duplicate service port %s", key)
	}
	candidates := []int{preferred, 0}
	old := w.state.Ports[key]
	if old.Requested == preferred {
		candidates = append([]int{old.Local}, candidates...)
	}
	for _, n := range candidates {
		if w.reserved[n] {
			continue
		}
		if old.Local != n || !w.owns(key, old) {
			listener, err := net.Listen("tcp4", "127.0.0.1:"+strconv.Itoa(n))
			if err != nil {
				continue
			}
			n = listener.Addr().(*net.TCPAddr).Port
			listener.Close()
			if w.reserved[n] {
				continue
			}
		}
		w.reserved[n] = true
		w.ports[key] = binding{Local: n, Requested: preferred}
		return n, nil
	}
	return 0, fmt.Errorf("no free port for %s", key)
}

func (w *workspace) stop(ports map[string]binding) {
	for key, b := range ports {
		if w.owns(key, b) {
			syscall.Kill(b.PID, syscall.SIGTERM)
		}
	}
	if len(ports) > 0 {
		time.Sleep(150 * time.Millisecond)
	}
}

func (w *workspace) forward(ports map[string]binding) (err error) {
	var started []*os.Process
	defer func() {
		if err != nil {
			for _, p := range started {
				p.Kill()
			}
		}
	}()
	for key, b := range ports {
		path := filepath.Join(w.dir, strings.ReplaceAll(key, ":", "-")+".log")
		f, e := os.Create(path)
		if e != nil {
			return e
		}
		cmd := w.forwardCommand(key, b)
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		cmd.Stdout = f
		cmd.Stderr = f
		err = cmd.Start()
		f.Close()
		if err != nil {
			return err
		}
		started = append(started, cmd.Process)
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		deadline := time.Now().Add(15 * time.Second)
		for {
			data, e := os.ReadFile(path)
			if e != nil {
				return e
			}
			if strings.Contains(string(data), "Forwarding from ") {
				break
			}
			if time.Now().After(deadline) {
				return fmt.Errorf("forward timed out, see %s", path)
			}
			select {
			case e := <-done:
				return fmt.Errorf("port forward failed (%v), see %s", e, path)
			case <-time.After(100 * time.Millisecond):
			}
		}
		b.PID = cmd.Process.Pid
		w.state.Ports[key] = b
	}
	return stack.Save(w.path, w.state)
}

func printPorts(ports map[string]binding) {
	for _, key := range slices.Sorted(maps.Keys(ports)) {
		fmt.Printf("%-28s 127.0.0.1:%d\n", key, ports[key].Local)
	}
}

func (w *workspace) operate(action string, args []string) error {
	switch action {
	case "ui":
		return w.dashboard()
	case "ports":
		printPorts(w.state.Ports)
		return nil
	case "down":
		if err := w.Verify(); err != nil {
			return err
		}
		if err := w.ReconcileReleases(w.state.Releases); err != nil {
			return err
		}
		w.state.Releases = nil
		w.stop(w.state.Ports)
		if err := stack.Run(w.Kube("delete", "deployment,daemonset,job,service", "-l", "bothy.dev/workspace="+w.Owner, "--ignore-not-found", "--wait=true")); err != nil {
			return err
		}
		w.state.HTTP = nil
		w.state.Phase = "stopped"
		w.state.Ports = nil
		if err := stack.Save(w.path, w.state); err != nil {
			return err
		}
		fmt.Println("Stopped. Bothy data volumes and secrets retained.")
		return nil
	}
	target := "deployment/" + args[0]
	if r, ok := w.state.Releases[args[0]]; ok {
		target = "deployment/" + r.Deployment
	}
	switch action {
	case "shell":
		cmd := w.Kube("exec", "-it", target, "--", "sh")
		cmd.Stdin = os.Stdin
		return stack.Run(cmd)
	case "restart":
		if err := stack.Run(w.Kube("rollout", "restart", target)); err != nil {
			return err
		}
		if err := stack.Run(w.Kube("rollout", "status", target, "--timeout=300s")); err != nil {
			return err
		}
		if w.state.Phase == "running" {
			subset := maps.Clone(w.state.Ports)
			maps.DeleteFunc(subset, func(k string, v binding) bool { return !strings.HasPrefix(k, args[0]+":") })
			w.stop(subset)
			return w.forward(subset)
		}
	}
	return nil
}

func (w *workspace) check(diagnostics bool) error {
	tools := []string{"kubectl", "kustomize", "skaffold"}
	probe := exec.Command("docker", "info")
	if w.Backend == "kind" {
		tools = append(tools, "docker", "kind")
	} else {
		tools = append(tools, "container")
		probe = exec.Command("container", "cluster", "list", "--quiet")
	}
	if slices.Contains(w.Plan.Addons, "aws-services") {
		tools = append(tools, "aws")
	}
	if slices.Contains(w.Plan.Addons, "secrets") {
		tools = append(tools, "kubeseal")
	}
	for _, f := range w.Plan.Functions {
		if a := f.Artifact; a != nil {
			if a.GitHub != "" {
				tools = append(tools, "gh")
			}
			if a.GitLab != "" {
				tools = append(tools, "glab")
			}
		}
	}
	var missing []string
	for _, tool := range tools {
		if _, err := exec.LookPath(tool); err != nil {
			missing = append(missing, tool)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("install missing tools: %s", strings.Join(missing, ", "))
	}
	if err := probe.Run(); err != nil {
		if w.Backend == "kind" {
			return errors.New("start Docker for Kind")
		}
		return errors.New("run container system start")
	}
	var stat syscall.Statfs_t
	if err := syscall.Statfs(w.home, &stat); err != nil {
		return err
	}
	fmt.Printf("Runtime: %s  Cluster: %s  Namespace: %s  Free: %.1f GiB\n", w.Backend, w.Cluster, w.Namespace, float64(stat.Bavail)*float64(stat.Bsize)/(1<<30))
	if diagnostics {
		fmt.Printf("Host: %s/%s", runtime.GOOS, runtime.GOARCH)
		var memory uint64
		switch runtime.GOOS {
		case "darwin":
			if value, err := exec.Command("sysctl", "-n", "hw.memsize").Output(); err == nil {
				memory, _ = strconv.ParseUint(strings.TrimSpace(string(value)), 10, 64)
			}
		case "linux":
			if info, err := os.ReadFile("/proc/meminfo"); err == nil {
				if n, _ := fmt.Sscanf(string(info), "MemTotal: %d kB", &memory); n == 1 {
					memory *= 1024
				}
			}
		}
		if memory > 0 {
			fmt.Printf("  RAM: %.1f GiB", float64(memory)/(1<<30))
		}
		fmt.Println()
		for _, preload := range w.Plan.Preload {
			if preload.Platform != "linux/"+runtime.GOARCH {
				fmt.Printf("Check support for %s on this host before launching %s.\n", preload.Platform, preload.Image["newName"])
			}
		}
		for _, key := range slices.Sorted(maps.Keys(w.ports)) {
			if b := w.ports[key]; b.Requested != b.Local {
				fmt.Printf("%s prefers %d, using host port %d.\n", key, b.Requested, b.Local)
			}
		}
	}
	builds := strings.Join(w.Plan.Build, ", ")
	if builds == "" {
		builds = "published images only"
	}
	addons := strings.Join(append(w.Plan.Addons, w.Plan.Extensions...), ", ")
	if addons == "" {
		addons = "none"
	}
	fmt.Println("Build:", builds)
	fmt.Println("Add-ons:", addons)
	printPorts(w.ports)
	return nil
}

func (w *workspace) launch(action string, c stack.Config) (err error) {
	live := action == "dev" || action == "up"
	if live && (len(w.state.Releases) > 0 || slices.Contains([]string{"running", "starting", "watching"}, w.state.Phase)) && (w.Backend != w.state.Runtime || w.Cluster != w.state.Cluster) {
		return errors.New("run bothy down before changing cluster or runtime")
	}
	fmt.Fprintln(os.Stderr, "Bothy ·", state{Name: c.Name, Environment: w.state.Environment})
	w.Out, err = os.MkdirTemp(filepath.Join(w.Root, "deployments/k8s/overlays"), ".bothy-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(w.Out)
	if err = w.Bind(); err != nil {
		return err
	}
	w.ports = map[string]binding{}
	w.reserved = map[int]bool{}
	var setup *os.File
	if live {
		setup, err = stack.Lock(filepath.Join(w.home, "setup.lock"), false)
		if err != nil {
			return err
		}
		defer setup.Close()
		if err = w.reservePorts(); err != nil {
			return err
		}
	}
	if err = w.Configure(c, live, w.allocate); err != nil {
		return err
	}
	for key, b := range w.ports {
		name, _, _ := strings.Cut(key, ":")
		if r, ok := w.Plan.Releases[name]; ok {
			b.Service = r.Service
			w.ports[key] = b
		}
	}
	if action == "render" {
		return w.Skaffold("render")
	}
	if err = w.check(!live); err != nil || !live {
		return err
	}
	if slices.Contains(w.Plan.Presets, "kafka") {
		if kafka, ok := w.ports["kafka:29092"]; ok {
			kafka.Advertised = true
			w.ports["kafka:29092"] = kafka
		}
	}
	w.stop(w.state.Ports)
	previous := w.state.Selected
	w.state = state{Releases: w.state.Releases, Name: c.Name, Environment: w.state.Environment, Path: w.file, Runtime: w.Backend, Cluster: w.Cluster, Namespace: w.Namespace, Phase: "starting", Ports: w.ports, Sources: w.state.Sources, Selected: previous, Builds: w.Plan.Build, Projects: slices.Sorted(maps.Keys(c.Projects))}
	if err = stack.Save(w.path, w.state); err != nil {
		return err
	}
	defer func() {
		if err != nil && w.state.Phase == "starting" {
			w.state.Phase = "failed"
			w.state.Ports = nil
			err = errors.Join(err, stack.Save(w.path, w.state))
		}
	}()
	if err = w.Setup(); err != nil {
		return err
	}
	if err = w.ReconcileReleases(w.state.Releases); err != nil {
		return err
	}
	selected := slices.Clone(w.Plan.Extensions)
	for n, p := range c.Projects {
		if *p.Deploy {
			selected = append(selected, n)
		}
	}
	for _, n := range previous {
		_, wasHelm := w.state.Releases[n]
		_, isHelm := w.Plan.Releases[n]
		if (!slices.Contains(selected, n) || isHelm && !wasHelm) && stack.Name.MatchString(n) {
			if err = stack.Run(w.Kube("delete", "deployment,service", "-l", "bothy.dev/workspace="+w.Owner+",bothy.dev/project="+n)); err != nil {
				return err
			}
		}
	}
	w.state.HTTP = map[string]int{}
	for name, p := range c.Projects {
		if *p.Deploy && p.HTTPPort != 0 {
			w.state.HTTP[name] = p.HTTPPort
		}
	}
	w.state.Releases = w.Plan.Releases
	w.state.Selected = selected
	if err = stack.Save(w.path, w.state); err != nil {
		return err
	}
	setup.Close()
	if err = w.Prepare(); err != nil {
		return err
	}
	if action == "dev" {
		w.state.Phase = "watching"
		if err = stack.Save(w.path, w.state); err != nil {
			return err
		}
		interrupts := make(chan os.Signal, 1)
		signal.Notify(interrupts, os.Interrupt, syscall.SIGTERM)
		defer signal.Stop(interrupts)
		err = w.Skaffold("dev")
		w.state.Phase = "watch ended"
		w.state.Ports = nil
		return errors.Join(err, stack.Save(w.path, w.state))
	}
	if err = w.Skaffold("run"); err != nil {
		return err
	}
	if err = w.forward(w.ports); err != nil {
		return err
	}
	w.state.Phase = "running"
	if err = stack.Save(w.path, w.state); err != nil {
		return err
	}
	printPorts(w.state.Ports)
	fmt.Println("Ready. Run bothy down to stop.")
	return nil
}

package workspace

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/craigh33/bothy/internal/config"
	"github.com/craigh33/bothy/internal/store"
)

func (w *Workspace) forwardCommand(key string, b Binding) *exec.Cmd {
	name, port, _ := strings.Cut(key, ":")
	if b.Service != "" {
		name = b.Service
	}
	return w.Kube("port-forward", "--address=127.0.0.1", "service/"+name, fmt.Sprintf("%d:%s", b.Local, port))
}

// Owns verifies that a saved PID still runs the expected forward command.
func (w *Workspace) Owns(key string, b Binding) bool {
	return w.OwnsContext(context.Background(), key, b)
}

// OwnsContext bounds process verification by the caller's remaining time.
func (w *Workspace) OwnsContext(ctx context.Context, key string, b Binding) bool {
	if b.PID <= 0 {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	ps := exec.CommandContext(ctx, "ps", "-ww", "-p")
	ps.Args = append(ps.Args, strconv.Itoa(b.PID), "-o", "command=")
	output, err := ps.Output()
	if err != nil {
		return false
	}
	actual := strings.TrimSpace(string(output))
	want := strings.Join(w.forwardCommand(key, b).Args, " ")
	return actual == want || strings.HasSuffix(actual, "/"+want)
}

func (w *Workspace) reservePorts() error {
	list, err := List(w.Home)
	if err != nil {
		return err
	}
	w.unknownReservations = list.Unreadable != nil
	if w.unknownReservations {
		fmt.Fprintln(os.Stderr, "bothy:", list.Unreadable)
	}
	for _, st := range list.States {
		if st.Namespace != w.Namespace && st.active() {
			for _, b := range st.Ports {
				w.reserved[b.Local] = true
			}
		}
	}
	return nil
}

// Repair restarts missing forwards without redeploying workloads.
func (w *Workspace) Repair() (err error) {
	if w.State.Phase != phaseRunning {
		return errors.New("port repair requires a workspace started with bothy up")
	}
	if err := w.Verify(); err != nil {
		return err
	}
	setup, err := store.Lock(filepath.Join(w.Home, "setup.lock"), false)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, setup.Close()) }()
	w.ports = map[string]Binding{}
	w.reserved = map[int]bool{}
	if err = w.reservePorts(); err != nil {
		return err
	}
	for _, key := range slices.Sorted(maps.Keys(w.State.Ports)) {
		b := w.State.Ports[key]
		if w.Owns(key, b) {
			continue
		}
		name, raw, _ := strings.Cut(key, ":")
		port, err := strconv.Atoi(raw)
		if err != nil || port < 1 || port > 65535 || !config.Name.MatchString(name) {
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

func (w *Workspace) allocate(name string, port, preferred int) (int, error) {
	key := fmt.Sprintf("%s:%d", name, port)
	if _, ok := w.ports[key]; ok {
		return 0, fmt.Errorf("duplicate service port %s", key)
	}
	candidates := []int{preferred, 0}
	old := w.State.Ports[key]
	if old.Requested == preferred {
		candidates = append([]int{old.Local}, candidates...)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var network net.ListenConfig
	var local int
	for _, n := range candidates {
		if w.reserved[n] {
			continue
		}
		if old.Local == n && w.Owns(key, old) {
			local = n
			break
		}
		if w.unknownReservations {
			return 0, fmt.Errorf("cannot verify port reservations for %s until all workspace files are readable", key)
		}
		listener, err := network.Listen(ctx, "tcp4", "127.0.0.1:"+strconv.Itoa(n))
		if err != nil {
			continue
		}
		addr, ok := listener.Addr().(*net.TCPAddr)
		if err := listener.Close(); err != nil {
			return 0, err
		}
		if !ok {
			return 0, errors.New("expected a TCP listener")
		}
		if !w.reserved[addr.Port] {
			local = addr.Port
			break
		}
	}
	if local == 0 {
		return 0, fmt.Errorf("no free port for %s", key)
	}
	w.reserved[local] = true
	w.ports[key] = Binding{Local: local, Requested: preferred}
	return local, nil
}

func (w *Workspace) stop(ports map[string]Binding) {
	for key, b := range ports {
		if w.Owns(key, b) {
			_ = syscall.Kill(b.PID, syscall.SIGTERM)
		}
	}
	if len(ports) > 0 {
		const stopDelay = 150 * time.Millisecond
		time.Sleep(stopDelay)
	}
}

func (w *Workspace) forward(ports map[string]Binding) (err error) {
	var started []*os.Process
	defer func() {
		if err != nil {
			for _, p := range started {
				if e := p.Kill(); e != nil && !errors.Is(e, os.ErrProcessDone) {
					err = errors.Join(err, e)
				}
			}
		}
	}()
	for key, b := range ports {
		path := filepath.Join(w.DataDir, strings.ReplaceAll(key, ":", "-")+".log")
		f, e := os.Create(path)
		if e != nil {
			return e
		}
		cmd := w.forwardCommand(key, b)
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		cmd.Stdout = f
		cmd.Stderr = f
		err = cmd.Start()
		if err == nil {
			started = append(started, cmd.Process)
		}
		err = errors.Join(err, f.Close())
		if err != nil {
			return err
		}

		if err = waitForForward(cmd, key, path); err != nil {
			return err
		}
		b.PID = cmd.Process.Pid
		w.State.Ports[key] = b
	}
	return store.Save(w.StatePath, w.State)
}

func waitForForward(cmd *exec.Cmd, key, path string) error {
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	deadline := time.Now().Add(15 * time.Second)
	for {
		data, e := os.ReadFile(path)
		if e != nil {
			return e
		}
		if strings.Contains(string(data), "Forwarding from ") {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("forward timed out, see %s", path)
		}
		select {
		case e := <-done:
			if e == nil {
				return fmt.Errorf("port forward exited before %s was ready, see %s", key, path)
			}
			return fmt.Errorf("port forward failed for %s, see %s: %w", key, path, e)
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// PrintPorts prints the active loopback addresses in service order.
func PrintPorts(ports map[string]Binding) {
	for _, key := range slices.Sorted(maps.Keys(ports)) {
		fmt.Fprintf(os.Stdout, "%-28s 127.0.0.1:%d\n", key, ports[key].Local)
	}
}

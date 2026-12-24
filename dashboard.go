package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"os/signal"
	"slices"
	"strings"
	"time"

	"golang.org/x/sys/unix"
	"golang.org/x/term"
)

type deployment struct {
	Metadata struct{ Name string }
	Status   struct{ ReadyReplicas int }
	Spec     struct{ Replicas int }
}

func (w *workspace) dashboard() error {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) || !term.IsTerminal(int(os.Stdout.Fd())) {
		return errors.New("bothy ui needs a terminal, use bothy status for plain output")
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	original, err := term.MakeRaw(fd)
	if err != nil {
		return err
	}
	defer term.Restore(fd, original)
	fmt.Print("\033[?1049h\033[?25l")
	defer fmt.Print("\033[?25h\033[?1049l")
	interrupts := make(chan os.Signal, 1)
	signal.Notify(interrupts, os.Interrupt, unix.SIGTERM)
	defer signal.Stop(interrupts)
	var d struct{ Items []deployment }
	var next time.Time
	index, message := 0, ""
	for {
		select {
		case <-interrupts:
			return nil
		default:
		}
		if time.Now().After(next) {
			b, err := os.ReadFile(w.path)
			if err != nil {
				return err
			}
			var current state
			if err = json.Unmarshal(b, &current); err != nil {
				return err
			}
			w.state = current
			out, err := w.Kube("get", "deployments", "-l", "bothy.dev/workspace="+w.Owner, "--request-timeout=5s", "-o", "json").Output()
			if err != nil {
				return err
			}
			if err = json.Unmarshal(out, &d); err != nil {
				return err
			}
			slices.SortFunc(d.Items, func(a, b deployment) int { return strings.Compare(a.Metadata.Name, b.Metadata.Name) })
			next = time.Now().Add(3 * time.Second)
		}
		width, height, err := term.GetSize(fd)
		if err != nil {
			return err
		}
		index = max(0, min(index, len(d.Items)-1))
		var view strings.Builder
		fmt.Fprintf(&view, "\033[H\033[2J\033[1m Bothy / %s · %s · %s\033[0m\r\n\r\n SERVICE              SOURCE     READY   PORTS          NEXT LAUNCH\r\n", w.state.Name, w.Backend, w.Namespace)
		start := max(0, index-height+7)
		for i := start; i < min(len(d.Items), start+height-6); i++ {
			v := d.Items[i]
			name := v.Metadata.Name
			source := "published"
			if !slices.Contains(w.state.Projects, name) {
				source = "add-on"
			} else if slices.Contains(w.state.Builds, name) {
				source = "local"
			}
			var ports []string
			for _, k := range slices.Sorted(maps.Keys(w.state.Ports)) {
				if strings.HasPrefix(k, name+":") {
					ports = append(ports, fmt.Sprint(w.state.Ports[k].Local))
				}
			}
			if i == index {
				view.WriteString("\033[7m")
			}
			row := fmt.Sprintf(" %-20.20s %-10s %-7s %-14.14s %s", name, source, fmt.Sprintf("%d/%d", v.Status.ReadyReplicas, v.Spec.Replicas), strings.Join(ports, ", "), w.state.Sources[name])
			fmt.Fprintf(&view, "%.*s\033[0m\r\n", max(width-1, 0), row)
		}
		if len(d.Items) == 0 {
			view.WriteString(" No deployments. Start with bothy up.")
		}
		fmt.Fprintf(&view, "\033[%d;1H %s\r\n ↑↓ select   l logs   s shell   r restart   d psql   b local   p published   q quit", max(1, height-1), message)
		if height < 8 || width < 48 {
			fmt.Print("\033[H\033[2JEnlarge terminal or press q")
		} else {
			fmt.Print(view.String())
		}
		n, err := unix.Poll([]unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}, 500)
		if errors.Is(err, unix.EINTR) || err == nil && n == 0 {
			continue
		}
		if err != nil {
			return err
		}
		var key [1]byte
		if _, err = os.Stdin.Read(key[:]); err != nil {
			return err
		}
		switch key[0] {
		case 'q', 3:
			return nil
		case 'k', 'A':
			index--
		case 'j', 'B':
			index++
		case 'l', 's', 'r', 'b', 'p', 'd':
			if len(d.Items) == 0 {
				continue
			}
			name := d.Items[index].Metadata.Name
			args := map[byte][]string{'d': {"db", "connect"}, 'l': {"logs"}, 's': {"shell"}, 'r': {"restart"}, 'b': {"use", "local"}, 'p': {"use", "published"}}[key[0]]
			if key[0] == 'd' && name != "postgres" {
				message = "Select postgres first."
				continue
			}
			if args[0] == "use" && !slices.Contains(w.state.Projects, name) {
				message = "Select an application first."
				continue
			}
			term.Restore(fd, original)
			fmt.Print("\033[?25h\033[?1049l")
			cmd := exec.Command(exe, append(args, name, "-f", w.file)...)
			cmd.Stdin = os.Stdin
			cmd.Stdout = os.Stdout
			cmd.Stderr = os.Stderr
			message = name + " · " + strings.Join(args, " ")
			if err = cmd.Run(); err != nil {
				message += " failed"
			} else {
				message += " complete"
			}
			select {
			case <-interrupts:
			default:
			}
			if _, err = term.MakeRaw(fd); err != nil {
				return err
			}
			fmt.Print("\033[?1049h\033[?25l")
			next = time.Time{}
		}
	}
}

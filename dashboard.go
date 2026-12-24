package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"slices"
	"strings"
	"time"

	"golang.org/x/sys/unix"
	"golang.org/x/term"
)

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
	var services []serviceStatus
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
			services, err = w.services()
			if err != nil {
				return err
			}
			next = time.Now().Add(3 * time.Second)
		}
		width, height, err := term.GetSize(fd)
		if err != nil {
			return err
		}
		index = max(0, min(index, len(services)-1))
		var view strings.Builder
		fmt.Fprintf(&view, "\033[H\033[2J\033[1m Bothy / %s · %s · %s\033[0m\r\n\r\n SERVICE           SOURCE     READY  RESTARTS  STATUS               PORTS        NEXT\r\n", w.state, w.Backend, w.Namespace)
		start := max(0, index-height+7)
		for i := start; i < min(len(services), start+height-6); i++ {
			v := services[i]
			if i == index {
				view.WriteString("\033[7m")
			}
			row := fmt.Sprintf(" %-17.17s %-10s %-6s %-9d %-20.20s %-12.12s %s", v.Name, v.Source, fmt.Sprintf("%d/%d", v.Ready, v.Desired), v.Restarts, v.Status, strings.Join(v.Ports, ", "), w.state.Sources[v.Name])
			fmt.Fprintf(&view, "%.*s\033[0m\r\n", max(width-1, 0), row)
		}
		if len(services) == 0 {
			view.WriteString(" No deployments. Start with bothy up.")
		}
		fmt.Fprintf(&view, "\033[%d;1H %s\r\n ↑↓ select   l logs   s shell   r restart   d db   b local   p published   q quit", max(1, height-1), message)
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
			if len(services) == 0 {
				continue
			}
			name := services[index].Name
			args := map[byte][]string{'d': {"db", "connect"}, 'l': {"logs"}, 's': {"shell"}, 'r': {"restart"}, 'b': {"use", "local"}, 'p': {"use", "published"}}[key[0]]
			if key[0] == 'd' && (services[index].Source != "add-on" || !slices.Contains([]string{"postgres", "mysql", "postgis"}, name)) {
				message = "Select a database add-on first."
				continue
			}
			if args[0] == "use" && !slices.Contains(w.state.Projects, name) {
				message = "Select an application first."
				continue
			}
			term.Restore(fd, original)
			fmt.Print("\033[?25h\033[?1049l")
			message = name + " · " + strings.Join(args, " ")
			if key[0] == 'd' {
				args = append(args, "--service")
			}
			cmd := exec.Command(exe, append(args, name, "-w", w.Owner)...)
			cmd.Stdin = os.Stdin
			cmd.Stdout = os.Stdout
			cmd.Stderr = os.Stderr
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

package cli

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"sync"
	"syscall"

	"github.com/craigh33/bothy/deployments"
	"github.com/craigh33/bothy/internal/workspace"
)

// A dashboard launch runs in its own process. Bind sets process-wide tool
// variables, and a watch can outlive the dashboard that started it.
func (app App) transition() error {
	const replyFD = 3
	var info syscall.Stat_t
	if err := syscall.Fstat(replyFD, &info); err != nil || info.Mode&syscall.S_IFMT != syscall.S_IFIFO {
		return errors.New("missing dashboard channel")
	}
	syscall.CloseOnExec(replyFD)
	reply := os.NewFile(replyFD, "workspace reply")
	var sent sync.Once
	report := func(err error) {
		sent.Do(func() {
			defer reply.Close()
			var message string
			if err != nil {
				message = err.Error()
			}
			_ = json.NewEncoder(reply).Encode(message)
		})
	}
	err := app.runTransition(func() { report(nil) })
	report(err)
	return err
}

func (app App) runTransition(ready func()) error {
	var change workspace.Transition
	err := json.NewDecoder(os.Stdin).Decode(&change)
	if err != nil {
		return err
	}
	var w workspace.Workspace
	if w.Home, err = workspace.Home(); err != nil {
		return err
	}
	if change.Action != workspace.Stop {
		if w.Root, err = deployments.Install(w.Home); err != nil {
			return err
		}
	}
	w.Commands = app.Commands
	w.WatchReady = ready
	return w.Apply(context.Background(), change)
}

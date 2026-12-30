package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/craigh33/bothy/internal/cloud/queue"
	"github.com/craigh33/bothy/internal/workspace"
)

func (cmd *invocation) queue(w *workspace.Workspace, action string, args []string) error {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	report := func(r queue.Result) error {
		if cmd.asJSON {
			return json.NewEncoder(os.Stdout).Encode(r)
		}
		fmt.Fprint(os.Stdout, r.Service, " ", r.Outcome)
		if r.Destination != "" {
			fmt.Fprint(os.Stdout, " ", r.Destination)
		}
		if r.Attempts != 0 {
			fmt.Fprint(os.Stdout, " · attempts ", r.Attempts)
		}
		fmt.Fprintln(os.Stdout)
		return nil
	}
	if action == actionPublish {
		result, err := w.Publish(ctx, args[0], args[1])
		if err != nil {
			return err
		}
		return report(result)
	}
	err := w.Listen(ctx, args[0], cmd.once, report)
	if errors.Is(ctx.Err(), context.Canceled) {
		return nil
	}
	return err
}

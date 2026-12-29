package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/workspace"
)

func (cmd *invocation) wait(w workspace.Workspace) error {
	if cmd.timeout <= 0 {
		return errors.New("provide a positive --timeout")
	}
	interrupt, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(interrupt, cmd.timeout)
	defer cancel()
	result, err := app.Wait(ctx, w)
	if cmd.asJSON {
		return errors.Join(err, json.NewEncoder(os.Stdout).Encode(result))
	}
	fmt.Fprintf(os.Stdout, "%s %s %s · %s\n", result.Context, result.Namespace, result.Phase, result.Reason)
	return err
}

package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/craigh33/bothy/internal/workspace"
)

func (cmd *invocation) invoke(w *workspace.Workspace, service, file string) error {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	result, err := w.Invoke(ctx, service, file)
	if err != nil {
		return err
	}
	encoder := json.NewEncoder(os.Stdout)
	if cmd.asJSON {
		return encoder.Encode(result)
	}
	if len(result.Response) == 0 {
		fmt.Fprintln(os.Stdout, "HTTP", result.Status)
		return nil
	}
	encoder.SetIndent("", "  ")
	return encoder.Encode(result.Response)
}

package cli

import (
	"context"
	"errors"
	"os"
	"time"

	"github.com/craigh33/bothy/internal/cli/output"
	"github.com/craigh33/bothy/internal/workspace"
	"github.com/craigh33/bothy/internal/workspace/status"
)

func printStatus(w *workspace.Workspace, pods, metrics, asJSON bool) error {
	if pods {
		if asJSON || metrics {
			return errors.New("use --pods separately from --json and --metrics")
		}
		if err := w.Commands.Run(w.Kube("get", "deployments,pods")); err != nil {
			return err
		}
		workspace.PrintPorts(w.State.Ports)
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	rows, err := status.Services(ctx, w)
	if err == nil && metrics {
		err = status.Measure(ctx, w, rows)
	}
	if err != nil {
		return err
	}
	return output.Status(os.Stdout, asJSON, metrics, rows)
}

package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/craigh33/bothy/internal/project/config"
	"github.com/craigh33/bothy/internal/workspace"
)

func (cmd *invocation) compose(action string, w *workspace.Workspace, cfg config.Config) error {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	switch action {
	case actionUp:
		if cfg.Compose == nil {
			return errors.New("use the saved Compose configuration or choose a fresh environment")
		}
		if err := w.StartCompose(ctx, cfg, cmd.opt, cmd.target); err != nil {
			return err
		}
		workspace.PrintPorts(w.State.Ports)
	case actionDown:
		if err := w.StopCompose(ctx); err != nil {
			return err
		}
		fmt.Fprintln(os.Stdout, "Stopped. Named volumes retained.")
	case actionStatus:
		if cmd.pods || cmd.metrics {
			return errors.New("use bothy status without Kubernetes options for Compose")
		}
		return printStatus(w, false, false, cmd.asJSON)
	case actionPorts:
		if cmd.repair {
			return errors.New("local Docker manages Compose ports")
		}
		if _, err := w.ComposeStatus(ctx); err != nil {
			return err
		}
		if cmd.asJSON {
			ports := map[string]string{}
			for key, b := range w.State.Ports {
				ports[key] = fmt.Sprintf("127.0.0.1:%d", b.Local)
			}
			return json.NewEncoder(os.Stdout).Encode(ports)
		}
		workspace.PrintPorts(w.State.Ports)
	default:
		return errors.New("use up, status, ports, wait, invoke, publish, listen or down for Compose")
	}
	return nil
}

package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/craigh33/bothy/internal/workspace"
	"github.com/craigh33/bothy/internal/workspace/linked"
)

func (cmd *invocation) linked(action, name string, w *workspace.Workspace) error {
	link, err := linked.Local(w, name)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	switch action {
	case actionDetach:
		if err := link.Detach(); err != nil {
			return err
		}
		fmt.Fprintln(os.Stdout, "Detached", name)
		return nil
	case actionAttach:
		health, err := link.Attach(ctx, cmd.target)
		if err != nil {
			return err
		}
		target := health.Target
		fmt.Fprintf(os.Stdout, "Attached %s · %s/%s/%s · %s (read-only)\n",
			name, target.Context, target.Namespace, target.Deployment, target.Container)
		return nil
	}
	inspection, err := link.Open(ctx)
	if err != nil {
		return err
	}
	switch action {
	case actionLogs:
		return inspection.Logs(context.Background(), cmd.tail, cmd.follow && !cmd.previous, cmd.previous)
	case actionEvents:
		return inspection.Events(ctx, cmd.warnings)
	}
	if cmd.metrics {
		inspection.Measure(ctx)
	}
	h := inspection.Health
	if cmd.asJSON {
		return json.NewEncoder(os.Stdout).Encode(h)
	}
	fmt.Fprintf(
		os.Stdout,
		"%s · %s/%s/%s · %s · %s (%d/%d)\n",
		name,
		h.Target.Context,
		h.Target.Namespace,
		h.Target.Deployment,
		h.Target.Container,
		h.Status,
		h.Ready,
		h.Desired,
	)
	if h.Usage != nil {
		const bytesPerMiB = 1 << 20
		fmt.Fprintf(os.Stdout, "CPU %.0fm · RAM %d MiB\n", h.Usage.CPU, h.Usage.Memory/bytesPerMiB)
	} else if cmd.metrics {
		fmt.Fprintln(os.Stdout, "Metrics unavailable")
	}
	return nil
}

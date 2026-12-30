package status

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/craigh33/bothy/internal/deploy/compose"
	"github.com/craigh33/bothy/internal/workspace"
)

func composeServices(ctx context.Context, w *workspace.Workspace) ([]Service, error) {
	live, err := w.ComposeStatus(ctx)
	if err != nil {
		return nil, err
	}
	rows := make([]Service, 0, len(live))
	for _, work := range live {
		row := Service{
			Name:     work.Name,
			Source:   compose.Runtime,
			Desired:  1,
			Status:   work.State,
			Restarts: work.Restarts,
		}
		switch {
		case work.State == "exited" && work.Exit == 0:
			row.Status = "Completed"
			row.Ready = 1
		case work.State == "exited":
			row.Status = "Failed"
		case work.State == running && work.Health == "healthy":
			row.Status = readyStatus
			row.Ready = 1
		case work.State == running && work.Health == "":
			row.Status = "Unverified"
		case work.State == running:
			row.Status = work.Health
		}
		ports := work.Loopback()
		for _, key := range slices.Sorted(maps.Keys(ports)) {
			row.Ports = append(row.Ports, fmt.Sprintf("127.0.0.1:%d", ports[key]))
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func (row *Summary) checkCompose(ctx context.Context, home string) {
	w := workspace.Workspace{Home: home, File: row.Path}
	if _, err := w.Open(row.Environment, "bothy-"+row.ID, false); err != nil || w.State.Compose == nil {
		row.Phase = "unreachable"
		return
	}
	services, err := composeServices(ctx, &w)
	if err != nil {
		row.Phase = "unreachable"
		return
	}
	ready, total := 0, len(services)
	for _, s := range services {
		ready += s.Ready
	}
	row.Ready, row.Total = &ready, &total
}

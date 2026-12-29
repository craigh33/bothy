package workspace

import (
	"context"
	"fmt"
	"os"
	"time"
)

type forwardUpdate struct {
	key string
	pid int
}

// A pod replacement ends its kubectl forward. Keep the assigned port reserved
// for this dev session and retry while Skaffold replaces the workload.
func (w *Workspace) watchForward(ctx context.Context, key string, b Binding, updates chan<- forwardUpdate) {
	const retry = time.Second
	failures := 0
	for ctx.Err() == nil {
		process, done, err := w.startForward(ctx, key, b)
		if err != nil {
			failures++
			if failures == 5 {
				fmt.Fprintln(os.Stderr, "Waiting for", key, "forward:", err)
			}
		} else {
			failures = 0
			stop := context.AfterFunc(ctx, func() { _ = process.Kill() })
			select {
			case updates <- forwardUpdate{key, process.Pid}:
			case <-ctx.Done():
			}
			err = <-done
			stop()
			if err != nil && ctx.Err() == nil {
				fmt.Fprintln(os.Stderr, "Reconnecting", key)
			}
			select {
			case updates <- forwardUpdate{key, 0}:
			case <-ctx.Done():
				return
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(retry):
		}
	}
}

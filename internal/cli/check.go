package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/craigh33/bothy/internal/workspace"
)

func (cmd *invocation) check(w *workspace.Workspace, app, alias string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	result := w.ConnectionStatus(ctx, app, alias)
	if cmd.asJSON {
		if err := json.NewEncoder(os.Stdout).Encode(map[string]string{
			"application": app, "connection": alias, "status": result,
		}); err != nil {
			return err
		}
	} else {
		fmt.Fprintf(os.Stdout, "%s → %s  %s\n", app, alias, result)
	}
	if result != "ready" {
		return errors.New("application access unconfirmed, check the running app's HTTP port and connection checkPath")
	}
	return nil
}

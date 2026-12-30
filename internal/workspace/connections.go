package workspace

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/craigh33/bothy/internal/project/config"
)

const unverified = "unverified"

func connectionChecks(cfg config.Config) map[string]string {
	checks := map[string]string{}
	for name, project := range cfg.Projects {
		if !*project.Deploy || project.HTTPPort == 0 {
			continue
		}
		for _, alias := range project.Connect {
			if path := cfg.Connections[alias].CheckPath; path != "" {
				checks[name+"/"+alias] = path
			}
		}
	}
	return checks
}

// ConnectionStatus asks the running application to check its dependency.
// Neither the remote URL nor its credentials are sent in this request.
func (w *Workspace) ConnectionStatus(ctx context.Context, app, alias string) string {
	path := w.State.ConnectionChecks[app+"/"+alias]
	if path == "" || w.State.HTTP[app] == 0 || w.State.Phase != phaseRunning && w.State.Phase != phaseWatching {
		return unverified
	}
	key := fmt.Sprintf("%s:%d", app, w.State.HTTP[app])
	resp := w.probeHTTP(ctx, key, path)
	if resp == nil {
		return unverified
	}
	defer func() { _ = resp.Body.Close() }()
	return connectionStatus(resp)
}

func connectionStatus(resp *http.Response) string {
	switch resp.StatusCode {
	case http.StatusNoContent:
		return "ready"
	case http.StatusUnauthorized, http.StatusForbidden:
		return "denied"
	case http.StatusBadGateway:
		if strings.EqualFold(resp.Header.Get("Bothy-Connection"), "dns") {
			return "dns"
		}
		return "unreachable"
	}
	return unverified
}

package workspace

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"

	"github.com/craigh33/bothy/internal/config"
)

const (
	kindBackend  = "kind"
	probeTimeout = 30 * time.Second
)

func appleAvailable(ctx context.Context) bool {
	return exec.CommandContext(ctx, "container", "cluster", "list", "--quiet").Run() == nil
}

// SelectRuntime chooses the cluster for this launch, reusing the saved runtime by default.
func (w *Workspace) SelectRuntime(backend, cluster string) error {
	w.Backend = backend
	if w.Backend == "" {
		w.Backend = w.State.Runtime
	}
	if w.Backend == "" {
		w.Backend = kindBackend
		ctx, cancel := context.WithTimeout(context.Background(), probeTimeout)
		defer cancel()
		if runtime.GOOS == "darwin" && appleAvailable(ctx) {
			w.Backend = "apple"
		}
	}
	w.Cluster = w.State.Cluster
	if w.Cluster == "" {
		w.Cluster = "bothy-local"
	}
	if cluster != "" {
		if !config.Slug.MatchString(cluster) {
			return errors.New("invalid cluster name")
		}
		w.Cluster = "bothy-" + cluster
	}

	w.Dir = filepath.Join(w.Home, "clusters")
	return nil
}

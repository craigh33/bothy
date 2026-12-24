package workspace

import (
	"errors"
	"os/exec"
	"path/filepath"
	"runtime"

	"github.com/craigh33/bothy/internal/config"
)

// SelectRuntime chooses the cluster for this launch, reusing the saved runtime by default.
func (w *Workspace) SelectRuntime(backend, cluster string) error {
	w.Backend = backend
	if w.Backend == "" {
		w.Backend = w.State.Runtime
	}
	if w.Backend == "" {
		w.Backend = "kind"
		if runtime.GOOS == "darwin" && exec.Command("container", "cluster", "list", "--quiet").Run() == nil {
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

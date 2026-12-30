package workspace

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"time"

	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/project/config"
)

const (
	macOS        = "darwin"
	kindBackend  = "kind"
	probeTimeout = 30 * time.Second
)

func appleAvailable(ctx context.Context) bool {
	return exec.CommandContext(ctx, "container", "cluster", "list", "--quiet").Run() == nil
}

// SelectRuntime reuses the workspace target unless a runtime or context is selected.
func (w *Workspace) SelectRuntime(o cluster.Options) error {
	w.Attempt = w.State.Attempt
	if o.Attempt != "" {
		if w.Attempt.ID != "" && w.Attempt.ID != o.Attempt {
			return errors.New("a different runner attempt owns this workspace")
		}
		w.Attempt.ID = o.Attempt
	}
	w.Provider = o.Runtime
	if w.Provider == "" {
		w.Provider = w.State.Runtime
		if o.Context != "" {
			w.Provider = cluster.Existing
		}
	}
	if w.Provider == "" {
		w.Provider = kindBackend
		ctx, cancel := context.WithTimeout(context.Background(), probeTimeout)
		defer cancel()
		if runtime.GOOS == macOS && appleAvailable(ctx) {
			w.Provider = "apple"
		}
	}
	w.Dir = filepath.Join(w.Home, "clusters")
	w.ClusterID, w.Kubeconfig, w.ImageMode, w.Registry = "", "", "", ""
	w.Native = false
	providers := cluster.Providers()
	i := slices.IndexFunc(providers, func(p cluster.Provider) bool { return p.Name == w.Provider })
	if i < 0 {
		return fmt.Errorf("unknown runtime %q, run bothy providers", w.Provider)
	}
	p := providers[i]
	if p.Managed {
		return w.managedRuntime(o)
	}
	if w.State.Runtime == p.Name {
		if w.State.Cluster == "" || w.State.ClusterID == "" || w.State.Kubeconfig == "" {
			return errors.New("missing saved Kubernetes target, restore the workspace state")
		}
		o.Context = cmp.Or(o.Context, w.State.Cluster)
	}
	o.Context = cmp.Or(o.Context, p.Context)
	if w.State.Runtime == p.Name && w.State.Cluster == o.Context {
		o.Kubeconfig = cmp.Or(o.Kubeconfig, w.State.Kubeconfig)
		w.ClusterID = w.State.ClusterID
	}
	return w.UseContext(p, o)
}

func (w *Workspace) managedRuntime(o cluster.Options) error {
	if o.Context != "" || o.Kubeconfig != "" || o.Registry != "" {
		return errors.New("--context, --kubeconfig and --registry require an existing Kubernetes runtime")
	}
	w.Backend = w.Provider
	w.Cluster = "bothy-local"
	if w.State.Runtime == w.Provider && w.State.Cluster != "" {
		w.Cluster = w.State.Cluster
	}
	if o.Cluster != "" {
		if !config.Slug.MatchString(o.Cluster) {
			return errors.New("invalid cluster name")
		}
		w.Cluster = "bothy-" + o.Cluster
	}
	w.Context = w.Cluster
	if w.Backend == kindBackend {
		w.Context = "kind-" + w.Cluster
	}
	return nil
}

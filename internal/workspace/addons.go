package workspace

import (
	"errors"
	"slices"
	"strings"

	"github.com/craigh33/bothy/internal/config"
)

// pendingAddons keeps both sets until setup and cleanup succeed. Older records
// only identify connected services through their forwarded ports.
func (s State) pendingAddons(planned []string) []string {
	previous := s.Addons
	if len(previous) == 0 {
		for key := range s.Ports {
			name, _, _ := strings.Cut(key, ":")
			if !slices.Contains(s.Selected, name) {
				previous = append(previous, name)
			}
		}
		previous = addonWorkloads(previous)
	}
	pending := slices.Concat(previous, addonWorkloads(planned))
	slices.Sort(pending)
	return slices.Compact(pending)
}

func addonWorkloads(addons []string) []string {
	var workloads []string
	services := config.Services()
	for _, name := range config.Builtins() {
		if _, ok := services[name]; ok && slices.Contains(addons, name) {
			workloads = append(workloads, name)
		}
	}
	if slices.Contains(workloads, config.LGTM) {
		workloads = append(workloads, "alloy")
		if slices.Contains(workloads, config.Ministack) {
			workloads = append(workloads, "vector")
		}
	}
	return workloads
}

func (w *Workspace) reconcileAddons() error {
	if w.Owner == "" || w.Namespace != "bothy-"+w.Owner {
		return errors.New("add-on cleanup requires a workspace namespace")
	}
	selected := addonWorkloads(w.Plan.Addons)
	selector := "bothy.dev/workspace=" + w.Owner + ",!bothy.dev/project,app.kubernetes.io/managed-by!=Helm"
	for _, name := range w.State.Addons {
		if slices.Contains(selected, name) {
			continue
		}
		kinds := "deployment,service"
		switch name {
		case config.LGTM, config.Postgres, config.Valkey, config.Ministack, config.Unleash:
		case "alloy":
			kinds = "deployment"
		case "vector":
			kinds = "daemonset"
		default:
			continue
		}
		if err := w.Commands.Run(w.Kube("delete", kinds, "-l", selector,
			"--field-selector", "metadata.name="+name, "--ignore-not-found", "--cascade=foreground")); err != nil {
			return err
		}
	}
	w.State.Addons = selected
	return nil
}

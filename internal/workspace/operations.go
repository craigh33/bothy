package workspace

import (
	"fmt"
	"maps"
	"os"
	"strings"

	"github.com/craigh33/bothy/internal/helm"
	"github.com/craigh33/bothy/internal/store"
)

// Operate performs an action against the previously deployed workspace.
func (w *Workspace) Operate(action string, args []string) error {
	if action == "ports" {
		PrintPorts(w.State.Ports)
		return nil
	}
	if err := w.CheckApproval(); err != nil {
		return err
	}
	if err := w.RequireManaged(args...); err != nil {
		return err
	}
	if err := w.Verify(); err != nil {
		return err
	}
	if action == "down" {
		return w.teardown()
	}
	target := "deployment/" + args[0]
	if r, ok := w.State.Releases[args[0]]; ok {
		target = "deployment/" + r.Deployment
	}
	switch action {
	case "shell":
		cmd := w.Kube("exec", "-it", target, "--", "sh")
		cmd.Stdin = os.Stdin
		return w.Commands.Run(cmd)
	case "restart":
		if err := w.Commands.Run(w.Kube("rollout", "restart", target)); err != nil {
			return err
		}
		if err := w.Commands.Run(w.Kube("rollout", "status", target, "--timeout=300s")); err != nil {
			return err
		}
		if w.State.Phase == phaseRunning {
			if err := w.CheckApproval(); err != nil {
				return err
			}
			subset := maps.Clone(w.State.Ports)
			maps.DeleteFunc(subset, func(k string, _ Binding) bool { return !strings.HasPrefix(k, args[0]+":") })
			w.stop(subset)
			return w.forward(subset)
		}
	}
	return nil
}

func (w *Workspace) teardown() error {
	if err := w.CheckApproval(); err != nil {
		return err
	}
	if err := helm.Reconcile(&w.Target, w.Plan.Releases, w.State.Releases); err != nil {
		return err
	}
	if err := w.CheckApproval(); err != nil {
		return err
	}
	w.State.Releases = nil
	w.stop(w.State.Ports)
	if err := w.Commands.Run(
		w.Kube(
			"delete",
			"deployment,daemonset,job,service",
			"-l",
			"bothy.dev/workspace="+w.Owner,
			"--ignore-not-found",
			"--wait=true",
		),
	); err != nil {
		return err
	}
	w.State.Addons = nil
	w.State.HTTP = nil
	w.State.Phase = "stopped"
	w.State.WatchID = ""
	w.State.WatchConfig = false
	w.State.DevServices = nil
	w.State.CleanupPending = false
	w.State.Ports = nil
	if err := store.Save(w.StatePath, w.State); err != nil {
		return err
	}
	fmt.Fprintln(os.Stdout, "Stopped. Bothy data volumes and secrets retained.")
	return nil
}

package tools

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/workspace"
)

// Prepare resolves desktop paths before validation so confirmation and execution use the same files.
func Prepare(w workspace.Workspace, tool app.Tool, values map[string]string) (app.Plan, error) {
	inputs := make(map[string]string, len(tool.Fields))
	for _, field := range tool.Fields {
		value, ok := values[field.Key]
		if !ok {
			value = field.Default
		}
		inputs[field.Key] = strings.TrimSpace(value)
	}
	if strings.HasSuffix(inputs[output], string(filepath.Separator)) {
		return app.Plan{}, errors.New("enter a filename for the snapshot")
	}
	project := filepath.Dir(w.File)
	for _, key := range []string{directory, file, compose, input, output, kubeconfig} {
		value := inputs[key]
		if value == "" {
			continue
		}
		base := project
		if key == compose {
			base = inputs[directory]
		}
		paths := []string{value}
		if key == kubeconfig {
			paths = filepath.SplitList(value)
		}
		for i, path := range paths {
			if path == "" || filepath.IsAbs(path) {
				continue
			}
			if !filepath.IsAbs(base) {
				return app.Plan{}, fmt.Errorf("choose an absolute path for %s", key)
			}
			paths[i] = filepath.Join(base, path)
		}
		inputs[key] = strings.Join(paths, string(filepath.ListSeparator))
	}
	return app.Prepare(w, tool.ID, inputs)
}

// Review lists the effective inputs bound to a command, including service defaults.
func Review(w workspace.Workspace, tool app.Tool, plan app.Plan) string {
	var b strings.Builder
	b.WriteString(plan.Confirmation())
	if w.File != "" && tool.ID != app.Init {
		fmt.Fprintf(&b, "\n\nWorkspace   %s\n%s", w.State, w.File)
		if w.State.Cluster != "" {
			fmt.Fprintf(&b, "\nCluster   %s", w.State.Cluster)
		}
	}
	for _, field := range tool.Fields {
		if v := plan.Value(field.Key); v != "" {
			fmt.Fprintf(&b, "\n%s   %s", field.Label, v)
		}
	}
	return b.String()
}

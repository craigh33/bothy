// Package tools prepares desktop commands and their review text.
package tools

import (
	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/workspace"
)

const (
	file       = "file"
	directory  = "directory"
	compose    = "compose"
	kubeconfig = "kubeconfig"
	input      = "input"
	output     = "output"
)

// Catalog adapts the shared command fields to the desktop's path conventions.
func Catalog(w workspace.Workspace, selected string) []app.Tool {
	items := app.Tools(w, selected)
	for _, tool := range items {
		for i := range tool.Fields {
			field := &tool.Fields[i]
			switch field.Key {
			case file, directory:
				if w.File == "" {
					field.Default = ""
					field.Hint = "Browse or enter an absolute path"
				} else {
					field.Hint = "Absolute or relative to the open project"
				}
			case compose:
				field.Hint = "Absolute or relative to the chosen directory"
			case input, kubeconfig:
				field.Hint = "Absolute or relative to the project config"
			case output:
				field.Hint = "New file, absolute or relative to the project config"
			}
		}
	}
	return items
}

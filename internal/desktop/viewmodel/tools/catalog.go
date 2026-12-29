// Package tools prepares desktop commands and their review text.
package tools

import (
	"slices"
	"strings"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/desktop/i18n"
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

// Search retains exact CLI matches and appends results found by their translated names.
func Search(catalog []app.Tool, query string) []app.Tool {
	hits := app.SearchTools(catalog, query)
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return hits
	}
	for _, item := range catalog {
		name := i18n.T(item.Group) + " " + i18n.T(item.Title)
		if !strings.Contains(strings.ToLower(name), q) {
			continue
		}
		if !slices.ContainsFunc(hits, func(t app.Tool) bool { return t.ID == item.ID }) {
			hits = append(hits, item)
		}
	}
	return hits
}

package app

import (
	"cmp"
	"fmt"
	"strings"

	"github.com/craigh33/bothy/internal/workspace"
)

const (
	exportPreset = "settings export"
	importPreset = "settings import"
	undoPreset   = "settings undo"
	libraryField = "library"
)

func settingsTools(profile Field) []Tool {
	name := Field{Key: nameField, Label: "Preset", Required: true, Hint: "Short lowercase name"}
	library := Field{Key: libraryField, Label: "Library file", Hint: "Leave blank for the Bothy library"}
	return []Tool{
		{
			ID:          exportPreset,
			Group:       workspaceGroup,
			Title:       "Export settings",
			Description: "Save this selection as a portable preset.",
			Confirm:     "Save this preset?",
			Fields:      []Field{name, library, profile},
		},
		{
			ID:          importPreset,
			Group:       workspaceGroup,
			Title:       "Import settings",
			Description: "Review defaults for this checkout.",
			Confirm:     "Apply these defaults to the next launch?",
			Fields:      []Field{name, library},
		},
		{
			ID:          undoPreset,
			Group:       workspaceGroup,
			Title:       "Undo import",
			Description: "Review the previous workspace defaults.",
			Confirm:     "Restore these defaults?",
		},
	}
}

type settingsPlan struct {
	request workspace.SettingsRequest
	review  workspace.SettingsReview
}

func (p *Plan) prepareSettings(v map[string]string) error {
	req := workspace.SettingsRequest{
		Action:  strings.TrimPrefix(p.tool.ID, "settings "),
		Name:    v[nameField],
		Library: v[libraryField],
		Profile: v[profileField],
	}
	review, err := p.target.Settings(req, "")
	if err != nil {
		return err
	}
	p.settings = &settingsPlan{request: req, review: review}
	return nil
}

// SettingsDiff renders the reviewed changes bound to the confirmation.
func (p *Plan) SettingsDiff(tr func(string, ...any) string) string {
	if p.infra != nil {
		return DescribeInfrastructure(*p.infra, tr)
	}
	if p.settings == nil {
		return ""
	}
	return DescribeSettings(p.settings.review, tr)
}

// DescribeSettings formats an offline review for all three interfaces.
func DescribeSettings(r workspace.SettingsReview, tr func(string, ...any) string) string {
	lines := []string{r.Project.Repository, r.Project.Config + " @ " + r.Project.Environment}
	unset := tr("default")
	for _, change := range r.Changes {
		lines = append(
			lines,
			fmt.Sprintf("%s   %s → %s", change.Field, cmp.Or(change.Before, unset), cmp.Or(change.After, unset)),
		)
	}
	if len(r.Changes) == 0 {
		lines = append(lines, tr("No changes."))
	}
	for _, choice := range r.Kept {
		lines = append(lines, tr("Keep local %s = %s", choice.Field, choice.After))
	}
	if r.Applied {
		lines = append(lines, tr("Settings saved."))
	}
	return strings.Join(lines, "\n")
}

func (p *Plan) applySettings() (Result, error) {
	s := p.settings
	review, err := p.target.Settings(s.request, s.review.ReviewID)
	if err != nil {
		return Result{}, err
	}
	result := Result{Output: DescribeSettings(review, fmt.Sprintf)}
	if review.Applied && s.request.Action != workspace.ExportSettings {
		w, openErr := Open(p.target)
		if openErr == nil {
			result.Opened = &w
		}
	}
	return result, nil
}

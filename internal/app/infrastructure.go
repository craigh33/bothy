package app

import (
	"fmt"
	"strings"
	"time"

	"github.com/craigh33/bothy/internal/project/config"
	"github.com/craigh33/bothy/internal/project/infrastructure"
)

const (
	importInfra = "infra import"
	undoInfra   = "infra undo"
)

func infrastructureTools() []Tool {
	return []Tool{
		{
			ID:          importInfra,
			Group:       workspaceGroup,
			Title:       "Import infrastructure",
			Description: "Review an environment export.",
			Confirm:     "Save these bindings for this checkout?",
			Fields:      []Field{{Key: inputField, Label: "Environment export", Required: true}},
		},
		{
			ID:          undoInfra,
			Group:       workspaceGroup,
			Title:       "Undo infrastructure import",
			Description: "Review the previous bindings.",
			Confirm:     "Restore these bindings for this checkout?",
		},
	}
}

// DescribeInfrastructure displays reviewed identities and owners without resource values.
func DescribeInfrastructure(r infrastructure.Review, tr func(string, ...any) string) string {
	lines := []string{tr("%s · %s · %s · %s", r.Source.Tool, r.Source.Stack, r.Environment, r.Source.Revision)}
	lines = append(lines, tr("Expires: %s", r.Source.ExpiresAt.Format(time.RFC3339)))
	if r.PreviousRevision != "" && r.PreviousRevision != r.Source.Revision {
		lines = append(lines, tr("Previous revision: %s", r.PreviousRevision))
	}
	for _, change := range r.Changes {
		line := tr(change.Action) + " " + change.Resource + " · " + tr(change.Mode) + " · " + change.Type
		if len(change.Fields) > 0 {
			line += " (" + strings.Join(change.Fields, ", ") + ")"
		}
		if len(change.Consumers) > 0 {
			line += " → " + strings.Join(change.Consumers, ", ")
		}
		lines = append(lines, line)
	}
	if r.Applied {
		lines = append(lines, tr("Bindings saved."))
	} else if r.ReviewID == "" {
		lines = append(lines, tr("No changes."))
	}
	return strings.Join(lines, "\n")
}

func (p *Plan) applyInfrastructure() (Result, error) {
	if p.infra.ReviewID == "" {
		return Result{Output: DescribeInfrastructure(*p.infra, fmt.Sprintf)}, nil
	}
	review, err := config.ReviewInfrastructure(p.target.File, p.Value(inputField), p.infra.ReviewID)
	if err != nil {
		return Result{}, err
	}
	return Result{Output: DescribeInfrastructure(review, fmt.Sprintf)}, nil
}

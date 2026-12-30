package workspace

import (
	"cmp"
	"errors"

	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/deploy/compose"
	"github.com/craigh33/bothy/internal/project/checkout"
	"github.com/craigh33/bothy/internal/project/config"
)

func (w *Workspace) composePlan(cfg config.Config, opt config.Options, target cluster.Options) (LaunchPlan, error) {
	if target != (cluster.Options{}) || opt.Published || len(opt.Services) > 0 {
		return LaunchPlan{}, errors.New(
			"compose plans accept a profile and environment without Kubernetes or image options",
		)
	}
	spec, err := cfg.Compose.Preview(checkout.Root(w.File), w.Owner, opt.Profile)
	if err != nil {
		return LaunchPlan{}, err
	}
	plan := LaunchPlan{
		SchemaVersion: 1,
		Name:          cfg.Name,
		ID:            w.Owner,
		Environment:   cmp.Or(w.State.Environment, defaultChoice),
		Runtime:       compose.Runtime,
		Compose:       &spec,
		Profile:       opt.Profile,
		Actions:       []string{"validate Compose model and Docker engine", "start isolated Compose services"},
		Permissions:   []string{"use local Docker", "pull images and retain named volumes"},
		Blockers:      []string{},
		Unknowns: []string{
			"Docker context",
			"merged configuration and interpolated values",
			"resource ownership and port availability",
		},
	}
	if len(spec.Findings) > 0 {
		plan.Blockers = append(plan.Blockers, "resolve Compose findings before launch")
	}
	if w.State.needsCleanup() {
		plan.Blockers = append(plan.Blockers, "stop the current workspace before starting Compose")
	}
	for _, service := range spec.Services {
		if service.Enabled {
			for _, link := range cfg.Compose.Links[service.Name] {
				plan.Endpoints = append(plan.Endpoints, service.Name+" "+link.Variable+" via "+link.Alias)
			}
		}
		if service.Build {
			plan.Blockers = append(plan.Blockers, service.Name+" requires a published image without build")
		}
		plan.Services = append(
			plan.Services,
			ServiceSelection{
				Name:     service.Name,
				Owner:    config.OwnerBothy,
				Enabled:  service.Enabled,
				Default:  service.Enabled,
				Source:   compose.Runtime,
				Override: defaultChoice,
			},
		)
	}
	return plan, nil
}

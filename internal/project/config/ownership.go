package config

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
)

// ServiceOwner identifies who controls the lifecycle of a service.
type ServiceOwner string

const (
	OwnerBothy    ServiceOwner = "bothy"
	OwnerSkaffold ServiceOwner = "skaffold"
	OwnerLinked   ServiceOwner = "linked"
)

// ExternalWorkload records a team deployment without importing its rollout or forwards.
type ExternalWorkload struct {
	Owner      ServiceOwner `json:"owner"`
	Context    string       `json:"context"`
	Namespace  string       `json:"namespace"`
	Deployment string       `json:"deployment"`
	Container  string       `json:"container,omitempty"`
}

// ExternalWorkloads reserves names outside the set of Bothy projects.
type ExternalWorkloads map[string]ExternalWorkload

// Skaffold selects an independent team pipeline and its dedicated target.
type Skaffold struct {
	File      string   `json:"file"`
	Modules   []string `json:"modules"`
	Profile   string   `json:"profile,omitempty"`
	Context   string   `json:"context"`
	Namespace string   `json:"namespace"`
}

// RequireManaged rejects a batch if it includes an externally operated service.
func (external ExternalWorkloads) RequireManaged(names ...string) error {
	for _, name := range names {
		if ref, ok := external[name]; ok {
			return fmt.Errorf("%s is owned by the team (%s), choose a Bothy-managed service", name, ref.Owner)
		}
	}
	return nil
}

func (c *Config) validateExternal(checkout bool) error {
	if len(c.External) == 0 {
		return nil
	}
	if checkout {
		return errors.New("external workloads require a CLI workspace")
	}
	contextName := regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:/@-]{0,252}$`)
	seen := map[[3]string]string{}
	for _, name := range slices.Sorted(maps.Keys(c.External)) {
		ref := c.External[name]
		if !Name.MatchString(name) || (ref.Owner != OwnerLinked && ref.Owner != OwnerSkaffold) {
			return fmt.Errorf("external %q requires a valid service name and owner linked or skaffold", name)
		}
		_, addon := c.Addons[name]
		if c.Projects[name] != nil || c.Jobs[name] != nil || addon {
			return fmt.Errorf("%s cannot be both managed and external", name)
		}
		if !contextName.MatchString(ref.Context) || strings.Contains(ref.Context, "://") ||
			!Name.MatchString(ref.Namespace) || !Name.MatchString(ref.Deployment) ||
			ref.Container != "" && !Name.MatchString(ref.Container) {
			return fmt.Errorf("%s: check external context, namespace, deployment and optional container", name)
		}
		key := [3]string{ref.Context, ref.Namespace, ref.Deployment}
		if first, ok := seen[key]; ok {
			return fmt.Errorf("%s and %s claim the same external deployment", first, name)
		}
		seen[key] = name
	}
	return nil
}

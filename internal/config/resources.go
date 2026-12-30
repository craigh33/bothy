package config

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// CloudResources lists objects to create inside a workspace emulator.
type CloudResources struct {
	Buckets       []string          `json:"buckets,omitempty"`
	Topics        []string          `json:"topics,omitempty"`
	Subscriptions map[string]string `json:"subscriptions,omitempty"`
	Containers    []string          `json:"containers,omitempty"`
	Queues        []string          `json:"queues,omitempty"`
}

// LocalResources returns the same declarations for offline review and launch.
func (c *Config) LocalResources() map[string]*CloudResources {
	selected := map[string]*CloudResources{}
	for name, a := range c.Addons {
		if a.Preset && a.Resources != nil {
			selected[name] = a.Resources
		}
	}
	return selected
}

// Validate also runs when provisioning from a saved plan.
func (r CloudResources) Validate(service string) error {
	groups := []struct {
		owner string
		kind  string
		names []string
	}{
		{GCS, "buckets", r.Buckets},
		{PubSub, "topics", r.Topics},
		{PubSub, "subscriptions", slices.Sorted(maps.Keys(r.Subscriptions))},
		{Azurite, "containers", r.Containers},
		{Azurite, "queues", r.Queues},
	}
	count := 0
	for _, group := range groups {
		if len(group.names) == 0 {
			continue
		}
		if service != group.owner {
			return fmt.Errorf("%s require %s", group.kind, group.owner)
		}
		if err := validateNames(service, group.names); err != nil {
			return fmt.Errorf("%s: %w", group.kind, err)
		}
		count += len(group.names)
	}
	if count == 0 {
		return errors.New("specify at least one resource")
	}
	for sub, topic := range r.Subscriptions {
		if !slices.Contains(r.Topics, topic) {
			return fmt.Errorf("subscription %s requires a declared topic", sub)
		}
	}
	return nil
}

func validateNames(service string, names []string) error {
	seen := map[string]bool{}
	for _, name := range names {
		if len(name) < 3 || !Name.MatchString(name) || strings.Contains(name, "--") {
			return errors.New(
				"expected 3–63 lowercase letters, digits or single hyphens, starting with a letter and ending with a letter or digit",
			)
		}
		if service != Azurite && strings.HasPrefix(name, "goog") {
			return errors.New("names starting with goog are reserved")
		}
		if seen[name] {
			return fmt.Errorf("duplicate name %s", name)
		}
		seen[name] = true
	}
	return nil
}

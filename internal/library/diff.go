package library

import (
	"maps"
	"slices"
	"strconv"
)

// Change describes a setting, without including any runtime or project values.
type Change struct {
	Field  string `json:"field"`
	Before string `json:"before"`
	After  string `json:"after"`
}

// Diff includes removals and distinguishes a missing override from false.
func (c Choices) Diff(next Choices) []Change {
	before, after := c.fields(), next.fields()
	keys := maps.Clone(before)
	maps.Copy(keys, after)
	changes := []Change{}
	for _, name := range slices.Sorted(maps.Keys(keys)) {
		if before[name] != after[name] {
			changes = append(changes, Change{name, before[name], after[name]})
		}
	}
	return changes
}

func (c Choices) fields() map[string]string {
	result := map[string]string{"profile": c.Profile}
	for name, value := range c.Services {
		result["services."+name] = strconv.FormatBool(value)
	}
	for name, value := range c.Sources {
		result["sources."+name] = value
	}
	return result
}

// WithLocal makes explicit workspace choices take precedence over imported defaults.
func (c Choices) WithLocal(services map[string]bool, sources map[string]string) Choices {
	next := Choices{Profile: c.Profile, Services: map[string]bool{}, Sources: map[string]string{}}
	maps.Copy(next.Services, c.Services)
	maps.Copy(next.Services, services)
	maps.Copy(next.Sources, c.Sources)
	maps.Copy(next.Sources, sources)
	return next
}

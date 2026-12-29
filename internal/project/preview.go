package project

import (
	"maps"
	"slices"
)

// ServicePreview contains the public fields displayed before creating a project.
type ServicePreview struct {
	Name  string
	Image string
	Ports []int
}

// Preview reports the services init would create, excluding environment values and commands.
func Preview(dir, image, composeFile string, port int) ([]ServicePreview, error) {
	projects, err := initialProjects(dir, image, composeFile, port)
	if err != nil {
		return nil, err
	}
	previews := make([]ServicePreview, 0, len(projects))
	for _, name := range slices.Sorted(maps.Keys(projects)) {
		p := projects[name]
		service := ServicePreview{Name: name, Image: p.Image}
		if p.Port > 0 {
			service.Ports = append(service.Ports, p.Port)
		}
		for _, binding := range p.Ports {
			service.Ports = append(service.Ports, binding.Port)
		}
		previews = append(previews, service)
	}
	return previews, nil
}

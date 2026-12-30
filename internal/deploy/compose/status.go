package compose

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
)

// Workload excludes the container environment, health command and diagnostic output.
type Workload struct {
	Name     string `json:"name"`
	State    string `json:"state"`
	Health   string `json:"health"`
	Exit     int    `json:"exit"`
	Restarts int    `json:"restarts"`
	Ports    map[string][]struct {
		Host string `json:"HostIp"`
		Port string `json:"HostPort"`
	} `json:"ports"`
}

const summary = `{"name":{{json (index .Config.Labels "com.docker.compose.service")}},"state":{{json .State.Status}},"health":{{with index .State "Health"}}{{json .Status}}{{else}}""{{end}},"exit":{{.State.ExitCode}},"restarts":{{.RestartCount}},"ports":{{json .NetworkSettings.Ports}}}`

// Status checks the current IDs before inspecting a narrow set of live fields.
func (e Engine) Status(ctx context.Context, i Instance) ([]Workload, error) {
	live, err := e.inspect(ctx, &i, container)
	if err != nil {
		return nil, err
	}
	if !slices.Equal(live, i.Containers) {
		return nil, ErrOwnership
	}
	if len(live) == 0 {
		return []Workload{}, nil
	}
	raw, err := e.output(ctx, nil, append([]string{container, "inspect", "--format", summary}, live...)...)
	if err != nil {
		return nil, err
	}
	rows := make([]Workload, 0, len(live))
	for line := range strings.Lines(raw) {
		var row Workload
		if json.Unmarshal([]byte(line), &row) != nil || !label.MatchString(row.Name) {
			return nil, errors.New("cannot read Compose service status")
		}
		rows = append(rows, row)
	}
	slices.SortFunc(rows, func(a, b Workload) int { return strings.Compare(a.Name, b.Name) })
	return rows, nil
}

// Loopback returns the actual published TCP ports. Missing ports stay unadvertised.
func (w *Workload) Loopback() map[string]int {
	ports := map[string]int{}
	for target, bindings := range w.Ports {
		for _, b := range bindings {
			port, err := strconv.ParseUint(b.Port, 10, 16)
			if err == nil && port > 0 && b.Host == loopback && strings.HasSuffix(target, "/tcp") {
				ports[w.Name+":"+strings.TrimSuffix(target, "/tcp")] = int(port)
			}
		}
	}
	return ports
}

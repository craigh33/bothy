package workspace

import (
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/workspace/status"
)

// Health is the observed deployment state or the reason reported by Kubernetes.
type Health string

const (
	Ready      Health = "Ready"
	NotRunning Health = "Not running"
	Unknown    Health = "Unknown"
	ReadOnly   Health = "Read-only"
)

// Row keeps the requested project state separate from the observed deployment.
type Row struct {
	Name, Source, Ready, Ports string
	CPU, Memory, Address       string
	Restarts                   int
	State                      Health
	Saved, Overridden, Stale   bool
	Selection                  int
	Enabled, Edited, Pinned    bool
}

// Rows includes disabled projects, add-ons and read-only external services.
func Rows(selection *app.Selection, snapshot app.Snapshot) []Row {
	choices := snapshot.Selections
	if selection != nil {
		choices = selection.Rows
	}
	live := make(map[string]status.Service, len(snapshot.Rows))
	for _, svc := range snapshot.Rows {
		if snapshot.ExternalOwner(svc.Name) == "" {
			live[svc.Name] = svc
		}
	}
	rows := make([]Row, 0, len(choices)+len(live))
	for i, c := range choices {
		if snapshot.ExternalOwner(c.Name) != "" {
			continue
		}
		row := Row{Name: c.Name, Selection: -1, Enabled: c.Enabled, Pinned: c.Pinned, Source: c.Source}
		if selection != nil {
			row.Selection, row.Edited = i, selection.Edited(i)
			row.Saved = selection.Saved(i).Enabled
			row.Overridden = c.Override != "default"
		} else {
			row.Saved = c.Enabled
		}
		switch svc, ok := live[c.Name]; {
		case ok:
			row.observe(svc, snapshot.Err)
			delete(live, c.Name)
		case snapshot.Err != nil:
			row.State = Unknown
		default:
			row.State = NotRunning
		}
		rows = append(rows, row)
	}
	for _, svc := range snapshot.Rows {
		if _, ok := live[svc.Name]; ok {
			row := Row{Name: svc.Name, Selection: -1}
			row.observe(svc, snapshot.Err)
			rows = append(rows, row)
		}
	}
	for _, ref := range snapshot.External {
		rows = append(rows, Row{Name: ref.Name, Selection: -1, State: ReadOnly, Source: string(ref.Owner)})
	}
	return rows
}

func (r *Row) observe(svc status.Service, err error) {
	r.Source = svc.Source
	r.Stale = err != nil
	r.State = Health(svc.Status)
	r.Restarts = svc.Restarts
	if svc.Usage != nil && err == nil {
		const mib = 1 << 20
		r.CPU = fmt.Sprintf("%.0f mCPU", svc.Usage.CPU)
		r.Memory = fmt.Sprintf("%.0f MiB", float64(svc.Usage.Memory)/mib)
	}
	if err == nil && svc.Status != "PortOffline" {
		for _, k := range slices.Sorted(maps.Keys(svc.Endpoints)) {
			address := svc.Endpoints[k]
			if u, e := url.Parse(address); e == nil && u.Host != "" && (u.Scheme == "http" || u.Scheme == "https") {
				r.Address = address
				break
			}
		}
	}
	r.Ready = fmt.Sprintf("%d/%d", svc.Ready, svc.Desired)
	r.Ports = strings.Join(svc.Ports, ", ")
}

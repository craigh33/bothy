package workspace

import (
	"fmt"
	"strings"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/status"
)

// Row keeps the requested project state separate from the observed deployment.
type Row struct {
	Name, Source, State, Ready, Ports string
	Selection                         int
	Enabled, Edited, Pinned           bool
}

// Rows includes disabled projects as well as deployments managed by add-ons.
func Rows(selection *app.Selection, snapshot app.Snapshot) []Row {
	choices := snapshot.Selections
	if selection != nil {
		choices = selection.Rows
	}
	live := make(map[string]status.Service, len(snapshot.Rows))
	for _, svc := range snapshot.Rows {
		live[svc.Name] = svc
	}
	rows := make([]Row, 0, len(choices)+len(live))
	for i, c := range choices {
		row := Row{Name: c.Name, Selection: -1, Enabled: c.Enabled, Pinned: c.Pinned, Source: c.Source}
		if selection != nil {
			row.Selection, row.Edited = i, selection.Edited(i)
		}
		switch svc, ok := live[c.Name]; {
		case ok:
			row.observe(svc, snapshot.Err)
			delete(live, c.Name)
		case !c.Enabled:
			row.State = "Disabled"
		case snapshot.Err != nil:
			row.State = "Unknown"
		default:
			row.State = "Not running"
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
	return rows
}

func (r *Row) observe(svc status.Service, err error) {
	r.Source = svc.Source
	if err != nil {
		r.State = "Unknown"
		return
	}
	r.State = svc.Status
	r.Ready = fmt.Sprintf("%d/%d", svc.Ready, svc.Desired)
	r.Ports = strings.Join(svc.Ports, ", ")
}

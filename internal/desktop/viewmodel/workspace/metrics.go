package workspace

import (
	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/workspace/status"
)

// Samples returns the current service's history only while live metrics are available.
func (m *Workspace) Samples() []status.Usage {
	s := m.Snapshot
	if !m.ChartsVisible() || s.Err != nil || s.UsageErr != nil || (m.View == app.Metrics && s.DetailErr != nil) ||
		s.Selected < 0 ||
		s.Selected >= len(s.Rows) {
		return nil
	}
	row := s.Rows[s.Selected]
	if row.Name != m.Selected || row.Usage == nil {
		return nil
	}
	return m.History[row.Name]
}

func (m *Workspace) recordUsage(s app.Snapshot) {
	before, after := m.Snapshot.State, s.State
	if before.Phase != after.Phase || before.ClusterID != after.ClusterID || before.WatchID != after.WatchID {
		clear(m.History)
	}
	if len(m.History) == 0 && !m.ChartsVisible() {
		return
	}
	const samples = 60
	live := make(map[string][]status.Usage, len(s.Rows))
	measure := m.ChartsVisible() && s.Err == nil && s.UsageErr == nil && (m.View != app.Metrics || s.DetailErr == nil)
	for _, row := range s.Rows {
		history := m.History[row.Name]
		if measure && row.Usage != nil {
			history = append(history[max(0, len(history)-samples+1):], *row.Usage)
		}
		if len(history) > 0 {
			live[row.Name] = history
		}
	}
	m.History = live
}

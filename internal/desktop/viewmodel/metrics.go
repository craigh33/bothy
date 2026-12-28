package viewmodel

import "github.com/craigh33/bothy/internal/status"

func (m *Workspace) recordUsage(rows []status.Service) {
	const samples = 60
	for _, row := range rows {
		if row.Usage == nil {
			continue
		}
		history := m.History[row.Name]
		m.History[row.Name] = append(history[max(0, len(history)-samples+1):], *row.Usage)
	}
}

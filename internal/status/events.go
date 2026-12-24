package status

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Events selects events for this service or warnings across the namespace.
func (r Service) Events(data []byte, warningsOnly bool) ([]string, error) {
	var result struct {
		Items []struct {
			InvolvedObject struct{ Kind, Name, UID string }
			Metadata       struct{ CreationTimestamp time.Time }
			Series         struct {
				LastObservedTime time.Time
				Count            int
			}
			LastTimestamp, EventTime time.Time
			Reason, Type, Message    string
			Count                    int
		}
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return nil, err
	}
	type event struct {
		at   time.Time
		text string
	}
	var entries []event
	for _, e := range result.Items {
		obj := e.InvolvedObject
		if warningsOnly {
			if e.Type != "Warning" {
				continue
			}
		} else {
			var match bool
			switch obj.Kind {
			case "Deployment":
				match = obj.Name == r.Deployment
			case "Service":
				match = obj.Name == r.service
			case "Pod":
				match = slices.ContainsFunc(r.Pods, func(p Pod) bool {
					return p.Name == obj.Name && (obj.UID == "" || p.UID == obj.UID)
				})
			}
			if !match {
				continue
			}
		}
		at := e.Metadata.CreationTimestamp
		for _, t := range []time.Time{e.LastTimestamp, e.EventTime, e.Series.LastObservedTime} {
			if t.After(at) {
				at = t
			}
		}
		count := ""
		if n := max(e.Count, e.Series.Count); n > 1 {
			count = fmt.Sprintf(" ×%d", n)
		}
		entries = append(
			entries,
			event{
				at,
				fmt.Sprintf(
					"%s  %s  %s%s  %s  · %s",
					at.Local().Format("15:04:05"),
					e.Type,
					e.Reason,
					count,
					strings.Join(strings.Fields(e.Message), " "),
					obj.Name,
				),
			},
		)
	}
	slices.SortStableFunc(entries, func(a, b event) int { return a.at.Compare(b.at) })
	var lines []string
	for _, e := range entries[max(0, len(entries)-150):] {
		lines = append(lines, e.text)
	}
	return lines, nil
}

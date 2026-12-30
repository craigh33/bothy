package status

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
)

type eventObject struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
	UID  string `json:"uid"`
}

func (r Service) matchesEvent(obj eventObject) bool {
	switch obj.Kind {
	case "Deployment":
		return obj.Name == r.Deployment
	case "Service":
		return obj.Name == r.service
	case "Pod":
		return slices.ContainsFunc(r.Pods, func(p Pod) bool {
			return p.Name == obj.Name && (obj.UID == "" || p.UID == obj.UID)
		})
	default:
		return false
	}
}

// Events selects events for this service or warnings across the namespace.
func (r Service) Events(data []byte, warningsOnly bool) ([]string, error) {
	const eventLimit = 150
	var result struct {
		Items []struct {
			InvolvedObject eventObject `json:"involvedObject"`
			Metadata       struct {
				CreationTimestamp time.Time `json:"creationTimestamp"`
			} `json:"metadata"`
			Series struct {
				LastObservedTime time.Time `json:"lastObservedTime"`
				Count            int       `json:"count"`
			} `json:"series"`
			LastTimestamp time.Time `json:"lastTimestamp"`
			EventTime     time.Time `json:"eventTime"`
			Reason        string    `json:"reason"`
			Type          string    `json:"type"`
			Message       string    `json:"message"`
			Count         int       `json:"count"`
		} `json:"items"`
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
		if warningsOnly && e.Type != "Warning" || !warningsOnly && !r.matchesEvent(obj) {
			continue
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
	for _, e := range entries[max(0, len(entries)-eventLimit):] {
		lines = append(lines, e.text)
	}
	return lines, nil
}

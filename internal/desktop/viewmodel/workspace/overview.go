package workspace

import (
	"maps"
	"slices"
	"strconv"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/app/sharing"
	"github.com/craigh33/bothy/internal/desktop/i18n"
)

// Field carries the unabridged value for inspection and copying.
type Field struct {
	Label, Value string
}

// Overview separates live measurements from the saved settings transcript.
type Overview struct {
	State, Address, Endpoint, Source, Ready, Restarts, Image string
	Metadata                                                 []Field
	Notes                                                    []string
}

// Describe selects the named service even if a refresh has reordered the table.
func Describe(s app.Snapshot, name string) Overview {
	var info Overview
	if name == "" {
		return info
	}
	if owner := s.ExternalOwner(name); owner != "" {
		info.State = i18n.T("Read-only")
		info.Source = i18n.T(string(owner))
		return info
	}
	for _, choice := range s.Selections {
		if choice.Name == name {
			info.Image = choice.Image
			break
		}
	}
	info.Notes = savedSettings(s, name)
	info.Notes = append(info.Notes, sharing.Lines(s.Preview(name), s.Updated, i18n.T)...)
	if s.DetailErr != nil {
		info.Notes = append(info.Notes, s.DetailErr.Error())
	}
	info.State = i18n.T("Not running")
	if s.Err != nil {
		info.State = i18n.T("Live state unavailable")
		return info
	}
	for _, svc := range s.Rows {
		if svc.Name != name {
			continue
		}
		var r Row
		r.observe(svc, nil)
		info.State = i18n.T(svc.Status)
		info.Source = i18n.T(svc.Source)
		info.Ready = r.Ready
		info.Restarts = strconv.Itoa(svc.Restarts)
		info.Address = r.Address
		info.Notes = append(info.Notes, serviceNotes(s, svc)...)
		for _, k := range slices.Sorted(maps.Keys(svc.Endpoints)) {
			info.Metadata = append(info.Metadata, Field{k, svc.Endpoints[k]})
			if info.Endpoint == "" {
				info.Endpoint = svc.Endpoints[k]
			}
		}
		for _, pod := range svc.Pods {
			info.Metadata = append(
				info.Metadata,
				Field{i18n.T("Pod"), pod.Name},
				Field{i18n.T("Node"), pod.Node},
				Field{i18n.T("Phase"), pod.Phase},
			)
		}
		if svc.ProxyHost != "" {
			info.Metadata = append(info.Metadata, Field{i18n.T("Proxy host"), svc.ProxyHost})
		}

		info.Metadata = append(
			info.Metadata,
			Field{i18n.T("Context"), svc.Context},
			Field{i18n.T("Namespace"), svc.Namespace},
		)
		break
	}
	info.Metadata = slices.DeleteFunc(info.Metadata, func(f Field) bool { return f.Value == "" })
	return info
}

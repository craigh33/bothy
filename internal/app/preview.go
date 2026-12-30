package app

import (
	"errors"
	"time"

	"github.com/craigh33/bothy/internal/project/config"
)

// ErrPreviewMissing means a managed service has no configured team URL.
var ErrPreviewMissing = errors.New("no team preview configured for this project")

// ReadPreview reads only declared project metadata, including local overrides.
func ReadPreview(file, project string) (config.Preview, error) {
	cfg, err := config.Read(file, false)
	if err != nil {
		return config.Preview{}, errors.New("check the project configuration and local override")
	}
	item := cfg.Projects[project]
	if item == nil {
		return config.Preview{}, errors.New("select a managed project")
	}
	if item.Preview == nil {
		return config.Preview{}, ErrPreviewMissing
	}
	return *item.Preview, nil
}

// Preview returns the declared link for a single managed service in this snapshot.
func (s *Snapshot) Preview(project string) config.Preview {
	if s.SelectionErr == nil {
		for _, item := range s.Selections {
			if item.Name == project {
				return item.Preview
			}
		}
	}
	return config.Preview{}
}

// PreviewLines keeps remote project information distinct from observed service health.
func PreviewLines(p config.Preview, now time.Time, text func(string, ...any) string) []string {
	if p.URL == "" {
		return nil
	}
	unknown := text("Unknown")
	revision, audience, expiry, owner := p.Revision, p.Audience, p.ExpiresAt, p.Owner
	if owner == "" {
		owner = unknown
	}
	if revision == "" {
		revision = unknown
	}
	if audience == "" {
		audience = unknown
	}
	if expiry == "" {
		expiry = unknown
	} else if p.Expired(now) {
		expiry += " · " + text("Expired")
	}
	lines := []string{text("Team preview · Configured, unverified"), p.URL, text("Revision") + "  " + revision,
		text("Owner") + "  " + owner, text("Audience") + "  " + audience, text("Expires") + "  " + expiry}
	if !PlatformPreviews().Enabled() {
		lines = append(lines, text(ShareUnavailable))
	}
	return lines
}

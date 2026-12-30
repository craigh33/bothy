package sharing

import (
	"errors"
	"time"

	"github.com/craigh33/bothy/internal/project/config"
)

// ErrMissing means a managed service has no configured team URL.
var ErrMissing = errors.New("no team preview configured for this project")

// Read reads only declared project metadata, including local overrides.
func Read(file, project string) (config.Preview, error) {
	cfg, err := config.Read(file, false)
	if err != nil {
		return config.Preview{}, errors.New("check the project configuration and local override")
	}
	item := cfg.Projects[project]
	if item == nil {
		return config.Preview{}, errors.New("select a managed project")
	}
	if item.Preview == nil {
		return config.Preview{}, ErrMissing
	}
	return *item.Preview, nil
}

// Lines keeps remote project information distinct from observed service health.
func Lines(p config.Preview, now time.Time, text func(string, ...any) string) []string {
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
	if !Platform().Enabled() {
		lines = append(lines, text(ShareUnavailable))
	}
	return lines
}

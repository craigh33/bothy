package config

import (
	"errors"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Preview describes an existing team link. Its metadata is supplied by the
// project and says nothing about the readiness or identity of a local workload.
type Preview struct {
	Owner     string `json:"owner"`
	URL       string `json:"url"`
	Revision  string `json:"revision"`
	Audience  string `json:"audience"`
	ExpiresAt string `json:"expiresAt" yaml:"expiresAt"`
}

var (
	previewHostLabel = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$`)
	previewPath      = regexp.MustCompile(`^(/[a-zA-Z0-9._~-]+)*/?$`)
	previewMetadata  = regexp.MustCompile(`^[a-zA-Z0-9][-a-zA-Z0-9 /._:@+]{0,127}$`)
)

func (p *Preview) validateURL() error {
	u, err := url.Parse(p.URL)
	if err != nil || !strings.HasPrefix(p.URL, "https://") || u.User != nil || u.Hostname() == "" ||
		strings.ContainsAny(p.URL, "?#%") || strings.HasSuffix(u.Host, ":") || !previewPath.MatchString(u.Path) {
		return errors.New("preview.url needs an HTTPS address without credentials, query, fragment or escaping")
	}
	if _, err = netip.ParseAddr(u.Hostname()); err != nil {
		for label := range strings.SplitSeq(u.Hostname(), ".") {
			if !previewHostLabel.MatchString(label) {
				return errors.New("invalid preview host")
			}
		}
	}
	if u.Port() != "" {
		if port, err := strconv.ParseUint(u.Port(), 10, 16); err != nil || port == 0 {
			return errors.New("invalid preview port")
		}
	}
	for segment := range strings.SplitSeq(u.Path, "/") {
		if segment == "." || segment == ".." {
			return errors.New("invalid preview path")
		}
	}
	return nil
}

func (p *Preview) validate(unsupported bool) error {
	if p == nil {
		return nil
	}
	if unsupported {
		return errors.New("preview is only supported for projects in bothy.yaml")
	}
	if err := p.validateURL(); err != nil {
		return err
	}
	for _, label := range []string{p.Owner, p.Revision, p.Audience} {
		if label != "" && !previewMetadata.MatchString(label) {
			return errors.New("preview owner, revision and audience must be short labels")
		}
	}
	if p.ExpiresAt != "" {
		if _, err := time.Parse(time.RFC3339, p.ExpiresAt); err != nil {
			return errors.New("preview.expiresAt needs an RFC3339 timestamp with a timezone")
		}
	}
	return nil
}

// Expired only considers a declared deadline. No link or cluster is contacted.
func (p *Preview) Expired(now time.Time) bool {
	if p.ExpiresAt == "" {
		return false
	}
	deadline, err := time.Parse(time.RFC3339, p.ExpiresAt)
	return err != nil || !now.Before(deadline)
}

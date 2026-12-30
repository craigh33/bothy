// Package preview coordinates private previews inside a trusted platform.
package preview

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/host/store"
)

var (
	ErrDenied   = errors.New("private preview unavailable")
	ErrConflict = errors.New("preview ownership changed")
	ErrPending  = errors.New("preview route not ready")
)

// Run binds one authenticated CI event to its immutable deployment. Project is
// a globally unique, stable platform ID. Generation increases per project and PR.
type Run struct {
	Project    string          `json:"project"`
	PR         uint64          `json:"pr"`
	Generation uint64          `json:"generation"`
	Revision   string          `json:"revision"`
	Owner      string          `json:"owner"`
	PolicyUID  string          `json:"policyUID"`
	ExpiresAt  time.Time       `json:"expiresAt"`
	Attempt    cluster.Attempt `json:"attempt"`
	ClusterID  string          `json:"clusterID"`
	Namespace  string          `json:"namespace"`
	Service    string          `json:"service"`
	ServiceUID string          `json:"serviceUID"`
	Port       uint16          `json:"port"`
}

func (r Run) name() string {
	return fmt.Sprintf("pr-%d-%s", r.PR, r.Project)
}

func (r Run) valid() bool {
	return r.PR > 0 && r.Generation > 0 && label.MatchString(r.Project) && label.MatchString(r.name()) &&
		r.Owner != "" && r.Revision != "" && r.PolicyUID != "" && !r.ExpiresAt.IsZero() &&
		r.Attempt.Valid() && r.ClusterID != "" && label.MatchString(r.Namespace) &&
		label.MatchString(r.Service) && r.ServiceUID != "" && r.Port != 0
}

// Protection is a live platform attestation for the exact gateway and run.
type Protection struct {
	Project           string
	PolicyUID         string
	PrivateListener   bool
	CurrentAttempt    bool
	TargetVerified    bool
	IndependentExpiry bool
}

// Membership is a fresh decision from the existing project policy.
type Membership struct {
	Subject   string
	Project   string
	PolicyUID string
	Member    bool
}

// Platform authenticates the calling job or visitor independently of the project.
// Resolve identifies the caller's attempt, even for a late cancellation.
// Verify checks the current run, resource UIDs, proxy policy and deadline.
// Membership authenticates the visitor and evaluates live project access.
type Platform interface {
	Resolve(ctx context.Context) (Run, error)
	Verify(ctx context.Context, run Run, gateway Gateway) (Protection, error)
	Membership(ctx context.Context, project string) (Membership, error)
}

// Service shares a private, durable directory across the platform's writers,
// authorisation proxy and expiry worker. Now defaults to the system clock.
type Service struct {
	Directory string
	Gateway   Gateway
	Platform  Platform
	Routes    Routes
	Now       func() time.Time
}

func (s *Service) available() bool {
	return s.Platform != nil && s.Routes != nil && s.Gateway.valid() && store.Private(s.Directory, true) == nil
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Service) resolve(ctx context.Context) (Run, error) {
	if !s.available() {
		return Run{}, ErrDenied
	}
	r, err := s.Platform.Resolve(ctx)
	r.ExpiresAt = r.ExpiresAt.UTC()
	const maxHost = 253
	if err != nil || !r.valid() || len(r.name()+"."+s.Gateway.Domain) > maxHost {
		return Run{}, ErrDenied
	}
	return r, nil
}

func (s *Service) protected(ctx context.Context, r Run) bool {
	proof, err := s.Platform.Verify(ctx, r, s.Gateway)
	return err == nil && proof.Project == r.Project && proof.PolicyUID == r.PolicyUID &&
		proof.PrivateListener && proof.CurrentAttempt && proof.TargetVerified && proof.IndependentExpiry &&
		ctx.Err() == nil && s.now().Before(r.ExpiresAt)
}

// Authorize returns the only permitted destination for one request to an
// exact host. The proxy must pin the target UIDs and end streams at ExpiresAt.
func (s *Service) Authorize(ctx context.Context, host string) (Run, error) {
	name, ok := strings.CutSuffix(host, "."+s.Gateway.Domain)
	if !ok || !label.MatchString(name) || !s.available() {
		return Run{}, ErrDenied
	}
	rec, err := s.load(name)
	if err != nil || rec.Phase != active || !s.now().Before(rec.Run.ExpiresAt) {
		return Run{}, ErrDenied
	}
	r := rec.Run
	m, err := s.Platform.Membership(ctx, r.Project)
	if err != nil || !m.Member || m.Subject == "" || m.Project != r.Project || m.PolicyUID != r.PolicyUID {
		return Run{}, ErrDenied
	}
	observed, err := s.observe(ctx, rec)
	if err != nil || !observed.Ready || !s.protected(ctx, r) {
		return Run{}, ErrDenied
	}
	// A handover or expiry can race a slow policy or Gateway API lookup.
	current, err := s.load(name)
	if err != nil || current != rec || ctx.Err() != nil || !s.now().Before(r.ExpiresAt) {
		return Run{}, ErrDenied
	}
	return r, nil
}

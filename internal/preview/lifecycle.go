package preview

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
)

// Publish binds the authenticated job to a stable HTTPS address. Retry an
// ErrPending with the same job after the controller observes the route.
func (s *Service) Publish(ctx context.Context) (string, error) {
	run, err := s.resolve(ctx)
	if err != nil {
		return "", err
	}
	return s.publish(ctx, run)
}

func (s *Service) publish(ctx context.Context, run Run) (string, error) {
	lock, current, err := s.lock(ctx, run.name())
	if err != nil {
		return "", err
	}
	defer func() { _ = lock.Close() }()
	if current.Phase == "" {
		current.Run, current.Gateway = run, s.Gateway
	} else if !current.accepts(run) {
		return "", ErrConflict
	}
	if !s.protected(ctx, run) {
		return "", ErrDenied
	}
	live, err := s.observe(ctx, current)
	if err != nil {
		return "", err
	}
	if current.Run == run && current.Phase == active && live.Version.UID == "" {
		return "", ErrConflict
	}
	if current.Run != run && current.UID == "" && live.Version.UID != "" {
		return "", ErrConflict
	}
	next := record{Run: run, Gateway: s.Gateway, Phase: pending}
	next.UID, next.Generation, next.Claim = live.Version.UID, live.Route.Generation, live.Route.Claim
	if live.Route != next.desired() {
		live, err = s.install(ctx, next, live.Version)
		if err != nil {
			return "", err
		}
	}
	next.UID, next.Generation, next.Claim = live.Version.UID, live.Route.Generation, live.Route.Claim
	if !live.Ready {
		return "", errors.Join(ErrPending, s.save(next))
	}
	if !s.protected(ctx, run) {
		return "", errors.Join(ErrDenied, s.save(next))
	}
	next.Phase = active
	if next != current {
		if err = s.save(next); err != nil {
			return "", err
		}
	}
	return "https://" + run.name() + "." + s.Gateway.Domain, nil
}

func (r record) accepts(run Run) bool {
	if run.Generation > r.Run.Generation {
		return r.Run.Attempt.Claim != run.Attempt.Claim
	}
	return r.Run == run && (r.Phase == pending || r.Phase == active)
}

func (s *Service) install(ctx context.Context, next record, expected Version) (Observation, error) {
	// Persist the high-water mark before any external write. A lost response
	// must leave admission closed and the new claim recoverable.
	if err := s.save(next); err != nil {
		return Observation{}, err
	}
	if err := s.Routes.Put(ctx, next.desired(), expected); err != nil {
		return Observation{}, err
	}
	live, err := s.observe(ctx, next)
	if err != nil {
		return Observation{}, err
	}
	if live.Route != next.desired() || live.Version == expected {
		return Observation{}, ErrConflict
	}
	return live, nil
}

// Cancel revokes only the caller's exact attempt. Retries cannot reopen it.
func (s *Service) Cancel(ctx context.Context) error {
	run, err := s.resolve(ctx)
	if err != nil {
		return err
	}
	lock, current, err := s.lock(ctx, run.name())
	if err != nil {
		return err
	}
	defer func() { _ = lock.Close() }()
	if current.Run != run {
		return ErrConflict
	}
	return s.retire(ctx, current)
}

// Reconcile is called periodically by the platform, independently of CI. A
// failed cleanup for one preview must not prevent expiry of other projects.
func (s *Service) Reconcile(ctx context.Context) error {
	if !s.available() {
		return ErrDenied
	}
	entries, err := os.ReadDir(s.Directory)
	if err != nil {
		return err
	}
	var failures error
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return errors.Join(failures, err)
		}
		name, ok := strings.CutSuffix(entry.Name(), ".json")
		if !ok || !label.MatchString(name) {
			continue
		}
		if err := s.reconcile(ctx, name); err != nil {
			failures = errors.Join(failures, fmt.Errorf("reconcile %s: %w", name, err))
		}
	}
	return failures
}

func (s *Service) reconcile(ctx context.Context, name string) error {
	lock, current, err := s.lock(ctx, name)
	if err != nil {
		return err
	}
	defer func() { _ = lock.Close() }()
	if current.Phase != retiring && s.now().Before(current.Run.ExpiresAt) {
		return nil
	}
	return s.retire(ctx, current)
}

func (s *Service) retire(ctx context.Context, rec record) error {
	if rec.Phase == retired || rec.Phase == "" {
		return nil
	}
	// Deny immediately, even when the route controller is unavailable.
	if rec.Phase != retiring {
		rec.Phase = retiring
		if err := s.save(rec); err != nil {
			return err
		}
	}
	live, err := s.observe(ctx, rec)
	if err != nil {
		return err
	}
	if live.Version.UID != "" {
		if rec.UID == "" {
			// A create lost its response. Only the verified publisher can
			// confirm ownership before a cleanup worker may delete it.
			return ErrConflict
		}
		if err := s.Routes.Delete(ctx, live.Route, live.Version); err != nil {
			return err
		}
	}
	rec.Phase = retired
	return s.save(rec)
}

package preview

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/craigh33/bothy/internal/host/store"
)

const (
	pending  = "pending"
	active   = "active"
	retiring = "retiring"
	retired  = "retired"
)

// During a handover the old or new annotations may be live until Put returns.
// Keep the last observed identity so recovery can distinguish those two cases.
type record struct {
	Run        Run     `json:"run"`
	Gateway    Gateway `json:"gateway"`
	Phase      string  `json:"phase"`
	UID        string  `json:"uid"`
	Generation uint64  `json:"generation"`
	Claim      string  `json:"claim"`
}

func (r record) desired() Route {
	return Route{Gateway: r.Gateway, Name: r.Run.name(), Generation: r.Run.Generation, Claim: r.Run.Attempt.Claim}
}

func (s *Service) load(name string) (record, error) {
	path := filepath.Join(s.Directory, name+".json")
	if err := store.Private(path, false); err != nil {
		return record{}, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return record{}, err
	}
	var rec record
	if err = json.Unmarshal(data, &rec); err != nil {
		return record{}, err
	}
	if !rec.Run.valid() || name != rec.Run.name() || rec.Gateway != s.Gateway {
		return record{}, ErrConflict
	}
	switch rec.Phase {
	case active:
		if rec.UID == "" || rec.Generation != rec.Run.Generation || rec.Claim != rec.Run.Attempt.Claim {
			return record{}, ErrConflict
		}
	case pending, retiring, retired:
	default:
		return record{}, ErrConflict
	}
	return rec, nil
}

func (s *Service) save(rec record) error {
	return store.Save(filepath.Join(s.Directory, rec.Run.name()+".json"), rec)
}

// lock serialises platform writers across processes. The authorisation path
// reads atomic snapshots so it never waits behind a blocked Kubernetes write.
func (s *Service) lock(ctx context.Context, name string) (*os.File, record, error) {
	const retry = 25 * time.Millisecond
	path := filepath.Join(s.Directory, name+".lock")
	lock, err := store.Lock(path, true)
	for errors.Is(err, syscall.EWOULDBLOCK) {
		select {
		case <-ctx.Done():
			return nil, record{}, ctx.Err()
		case <-time.After(retry):
			lock, err = store.Lock(path, true)
		}
	}
	if err != nil {
		return nil, record{}, err
	}
	rec, err := s.load(name)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, record{}, errors.Join(err, lock.Close())
	}
	return lock, rec, nil
}

func (s *Service) observe(ctx context.Context, rec record) (Observation, error) {
	desired := rec.desired()
	live, err := s.Routes.Lookup(ctx, s.Gateway, desired.Name)
	if err != nil || live == (Observation{}) {
		return Observation{}, err
	}
	if rec.Phase == "" || rec.Phase == retired || live.Version.UID == "" || live.Version.ResourceVersion == "" {
		return Observation{}, ErrConflict
	}
	if rec.UID != "" && rec.UID != live.Version.UID {
		return Observation{}, ErrConflict
	}
	previous := desired
	previous.Generation, previous.Claim = rec.Generation, rec.Claim
	if live.Route != desired && (rec.UID == "" || live.Route != previous) {
		return Observation{}, ErrConflict
	}
	return live, nil
}

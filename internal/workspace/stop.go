package workspace

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/craigh33/bothy/internal/host/store"
)

func (w *Workspace) watchPipe(id string) string {
	return filepath.Join(w.DataDir, "watch-"+id+".fifo")
}

// A fresh pipe per launch avoids PID reuse and lets idle watches sleep until asked to stop.
func (w *Workspace) listenStop(cancel context.CancelFunc) (func(), error) {
	const privatePipe = 0600
	w.selection.watchID = rand.Text()
	path := w.watchPipe(w.selection.watchID)
	if err := syscall.Mkfifo(path, privatePipe); err != nil {
		return nil, err
	}
	pipe, err := os.OpenFile(path, os.O_RDWR|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, errors.Join(err, os.Remove(path))
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		var request [1]byte
		if _, err := pipe.Read(request[:]); err == nil && request[0] == 1 {
			cancel()
		}
	}()
	return func() {
		// A blocking FIFO read on macOS needs an explicit wake-up before Close.
		_, _ = pipe.Write([]byte{0})
		<-done
		_ = pipe.Close()
		_ = os.Remove(path)
	}, nil
}

// StopWatch asks the dev session captured by Open to finish and waits for its
// launch lock. Callers must recheck the session after taking their own lock.
func (w *Workspace) StopWatch(ctx context.Context) error {
	const lockRetry = 50 * time.Millisecond
	if w.State.Phase != phaseWatching {
		return errors.New("workspace is not watching")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	retry := time.NewTicker(lockRetry)
	defer retry.Stop()
	requested := false
	for {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("waiting for bothy dev to stop: %w", err)
		}
		lock, err := store.Lock(filepath.Join(w.DataDir, "launch.lock"), true)
		if err != nil && !errors.Is(err, syscall.EWOULDBLOCK) {
			return err
		}
		err = w.checkWatch()
		if lock != nil {
			return errors.Join(err, lock.Close())
		}
		if err != nil {
			return err
		}
		if !requested {
			if err := w.requestStop(); err != nil {
				return err
			}
			requested = true
		}
		select {
		case <-ctx.Done():
		case <-retry.C:
		}
	}
}

func (w *Workspace) checkWatch() error {
	current, err := readState(w.StatePath, w.Owner)
	if err == nil && !current.sameLaunch(w.State) {
		return errors.New("workspace launch changed, refresh and try again")
	}
	return err
}

func (w *Workspace) requestStop() error {
	id := w.State.WatchID
	if !filepath.IsLocal(id) || filepath.Base(id) != id {
		return errors.New("no valid watch ID, stop bothy dev in its terminal")
	}
	pipe, err := os.OpenFile(w.watchPipe(id), os.O_WRONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ENXIO) {
		// The listener can close just before the caller releases the launch lock.
		return nil
	}
	if err != nil {
		return err
	}
	info, err := pipe.Stat()
	if err == nil {
		if info.Mode()&os.ModeNamedPipe == 0 {
			err = errors.New("invalid watch control pipe")
		} else {
			_, err = pipe.Write([]byte{1})
		}
	}
	return errors.Join(err, pipe.Close())
}

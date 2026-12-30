package workspace

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"github.com/craigh33/bothy/internal/cloud/emulator"
	"github.com/craigh33/bothy/internal/cloud/function"
	"github.com/craigh33/bothy/internal/cloud/queue"
	"github.com/craigh33/bothy/internal/deploy/compose"
	"github.com/craigh33/bothy/internal/host/store"
	"github.com/craigh33/bothy/internal/project/config"
)

const (
	queueKeyFile = "azurite-queue-key.json"
	queueKeySize = 32
)

func (w *Workspace) prepareQueueKey(spec *compose.Spec, plan compose.Plan) error {
	for _, svc := range plan.Services {
		if svc.Emulator == queue.Azurite {
			spec.AzureKey = make([]byte, queueKeySize)
			if _, err := rand.Read(spec.AzureKey); err != nil {
				return err
			}
			return store.Save(filepath.Join(w.DataDir, queueKeyFile), spec.AzureKey)
		}
	}
	return nil
}

func (w *Workspace) prepareQueues(ctx context.Context) error {
	startup, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	for _, service := range slices.Sorted(maps.Keys(w.State.Compose.Functions)) {
		target := w.State.Compose.Functions[service]
		if target.Trigger == nil {
			continue
		}
		for {
			if _, err := w.ComposeStatus(startup); err != nil {
				return err
			}
			broker, err := w.broker(*target.Trigger)
			if err == nil {
				err = broker.Prepare(startup)
			}
			if err == nil {
				break
			}
			select {
			case <-startup.Done():
				return fmt.Errorf("prepare %s trigger for %s: %w", target.Trigger.Provider, service, err)
			case <-time.After(time.Second):
			}
		}
	}
	return nil
}

func (w *Workspace) broker(t queue.Trigger) (queue.Broker, error) {
	var key []byte
	if t.Provider == queue.Azurite {
		path := filepath.Join(w.DataDir, queueKeyFile)
		if err := store.Private(path, false); err != nil {
			return nil, err
		}
		raw, err := os.ReadFile(path)
		if err != nil || json.Unmarshal(raw, &key) != nil || len(key) != queueKeySize {
			return nil, errors.New("cannot load local queue account")
		}
	}
	port := w.State.Ports[t.Service()+":"+strconv.Itoa(t.Port())].Local
	return emulator.Queue(t, port, key)
}

func (w *Workspace) queueTarget(service string) (function.Target, error) {
	s := w.State
	if s.Compose == nil || s.Phase != phaseRunning || s.CleanupPending || !slices.Contains(s.Selected, service) {
		return function.Target{}, errors.New("start a Compose workspace with a queue trigger first")
	}
	target := s.Compose.Functions[service]
	if target.Trigger == nil || !slices.Contains(s.Selected, target.Trigger.Service()) || target.Validate() != nil {
		return function.Target{}, errors.New("choose a function with a queue trigger enabled at launch")
	}
	return target, nil
}

// Publish sends just the fixture body. The event envelope is built by the consumer.
func (w *Workspace) Publish(ctx context.Context, service, file string) (queue.Result, error) {
	target, err := w.queueTarget(service)
	if err != nil {
		return queue.Result{}, err
	}
	data, err := function.ReadFixture(config.ProjectDir(w.File), file)
	if err != nil {
		return queue.Result{}, err
	}
	if _, err = w.ComposeStatus(ctx); err != nil {
		return queue.Result{}, err
	}
	broker, err := w.broker(*target.Trigger)
	if err != nil {
		return queue.Result{}, err
	}
	if err = broker.Publish(ctx, data, false); err != nil {
		return queue.Result{}, err
	}
	t := target.Trigger
	destination := t.Queue
	if t.Provider == queue.PubSub {
		destination = t.Topic
	}
	return queue.Result{Service: service, Outcome: queue.Published, Destination: destination}, nil
}

// Listen polls one source until interrupted or the recorded launch disappears.
func (w *Workspace) Listen(ctx context.Context, service string, once bool, report func(queue.Result) error) error {
	target, err := w.queueTarget(service)
	if err != nil {
		return err
	}
	lock, err := store.Lock(
		filepath.Join(w.DataDir, "listen-"+target.Trigger.Service()+"-"+target.Trigger.Consumer()+".lock"),
		true,
	)
	if err != nil {
		return errors.New("cannot lock this queue, check for a running listener")
	}
	defer lock.Close()
	for {
		result, err := w.deliver(ctx, service, target)
		if err != nil {
			return err
		}
		result.Service = service
		if once || result.Outcome != queue.Idle {
			if err = report(result); err != nil {
				return err
			}
		}
		if once {
			return nil
		}
		if result.Outcome == queue.Idle {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Second):
			}
		}
	}
}

func (w *Workspace) deliver(ctx context.Context, service string, target function.Target) (queue.Result, error) {
	const budget = 150 * time.Second
	delivery, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	t := *target.Trigger
	var port, source int
	verify := func() error {
		rows, err := w.ComposeStatus(delivery)
		if err != nil {
			return err
		}
		current := w.State.Ports[t.Service()+":"+strconv.Itoa(t.Port())].Local
		if current == 0 || source != 0 && current != source {
			return compose.ErrOwnership
		}
		source = current
		for _, row := range rows {
			if row.Name == service && row.State == "running" && (row.Health == "" || row.Health == "healthy") {
				port = row.Loopback()[service+":"+strconv.Itoa(target.Port)]
				if port != 0 {
					return nil
				}
			}
		}
		return errors.New("queue handler is not running or healthy")
	}
	if err := verify(); err != nil {
		return queue.Result{}, err
	}
	broker, err := w.broker(t)
	if err != nil {
		return queue.Result{}, err
	}
	return t.Deliver(delivery, broker, verify, func(data []byte) (json.RawMessage, error) {
		result, err := target.Invoke(delivery, port, data)
		return result.Response, err
	})
}

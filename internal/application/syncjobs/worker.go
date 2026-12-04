package syncjobs

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	domainsync "github.com/A1b3rt0M3rcad0/recursus/internal/domain/syncjobs"
)

// The worker only depends on scheduler operations; persistence adapters own
// transaction types and keep them out of the domain and adapter contracts.
type CompletionStore interface {
	ScheduleDue(context.Context, time.Time, []domainsync.AdapterKey) (int, error)
	ClaimSupported(context.Context, string, time.Duration, domainsync.ClaimLimits, []domainsync.AdapterKey) (domainsync.Claim, bool, error)
	Heartbeat(context.Context, domainsync.Claim, time.Duration) (time.Time, error)
	Complete(context.Context, domainsync.Claim, domainsync.Result) (domainsync.Run, error)
	Fail(context.Context, domainsync.Claim, domainsync.AttemptError, time.Time) (domainsync.FailureResult, error)
}

type Handler interface {
	Process(context.Context, domainsync.Claim) (domainsync.Result, error)
}

type HandlerFunc func(context.Context, domainsync.Claim) (domainsync.Result, error)

func (f HandlerFunc) Process(ctx context.Context, claim domainsync.Claim) (domainsync.Result, error) {
	return f(ctx, claim)
}

type Registry struct {
	mu       sync.RWMutex
	handlers map[domainsync.AdapterKey]Handler
}

func NewRegistry() *Registry {
	return &Registry{handlers: make(map[domainsync.AdapterKey]Handler)}
}

func (r *Registry) Register(sourceID, datasetID string, handler Handler) error {
	if sourceID == "" || datasetID == "" || handler == nil {
		return domainsync.ErrInvalid
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	key := domainsync.AdapterKey{SourceID: sourceID, DatasetID: datasetID}
	if _, exists := r.handlers[key]; exists {
		return fmt.Errorf("handler already registered for %s", key)
	}
	r.handlers[key] = handler
	return nil
}

func (r *Registry) lookup(sourceID, datasetID string) Handler {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.handlers[domainsync.AdapterKey{SourceID: sourceID, DatasetID: datasetID}]
}

func (r *Registry) Keys() []domainsync.AdapterKey {
	r.mu.RLock()
	defer r.mu.RUnlock()
	keys := make([]domainsync.AdapterKey, 0, len(r.handlers))
	for key := range r.handlers {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].SourceID != keys[j].SourceID {
			return keys[i].SourceID < keys[j].SourceID
		}
		return keys[i].DatasetID < keys[j].DatasetID
	})
	return keys
}

type Worker struct {
	Store         CompletionStore
	Registry      *Registry
	ID            string
	LeaseDuration time.Duration
	PollInterval  time.Duration
	Limits        domainsync.ClaimLimits
	Now           func() time.Time
}

func (w Worker) Run(ctx context.Context) error {
	if w.Store == nil || w.Registry == nil || w.ID == "" || w.LeaseDuration < 5*time.Second || w.PollInterval <= 0 {
		return domainsync.ErrInvalid
	}
	for {
		if _, err := w.Store.ScheduleDue(ctx, w.now(), w.Registry.Keys()); err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		worked, err := w.RunOnce(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		if worked {
			continue
		}
		timer := time.NewTimer(w.PollInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil
		case <-timer.C:
		}
	}
}

func (w Worker) RunOnce(ctx context.Context) (bool, error) {
	if w.Store == nil || w.Registry == nil || w.ID == "" || w.LeaseDuration < 5*time.Second {
		return false, domainsync.ErrInvalid
	}
	registered := w.Registry.Keys()
	if len(registered) == 0 {
		return false, nil
	}
	claim, found, err := w.Store.ClaimSupported(ctx, w.ID, w.LeaseDuration, w.Limits, registered)
	if err != nil || !found {
		return false, err
	}
	handler := w.Registry.lookup(claim.SourceID, claim.DatasetID)
	if handler == nil {
		_, err := w.Store.Fail(ctx, claim, domainsync.AttemptError{Code: "adapter_unavailable"}, w.now())
		return true, err
	}
	jobCtx, cancel := context.WithCancel(ctx)
	heartbeatDone := make(chan error, 1)
	go w.keepLease(jobCtx, cancel, claim, heartbeatDone)
	result, processErr := handler.Process(jobCtx, claim)
	cancel()
	heartbeatErr := <-heartbeatDone
	if heartbeatErr != nil && !errors.Is(heartbeatErr, context.Canceled) {
		if errors.Is(heartbeatErr, domainsync.ErrLeaseLost) {
			return true, nil
		}
		return true, heartbeatErr
	}
	if ctx.Err() != nil {
		// Leave the partition leased until expiry. A later process can resume it
		// from the last committed checkpoint without trusting partial work.
		return true, nil
	}
	if processErr != nil {
		var attemptErr domainsync.AttemptError
		if !errors.As(processErr, &attemptErr) {
			attemptErr = domainsync.AttemptError{Code: "adapter_error"}
		}
		_, err := w.Store.Fail(ctx, claim, attemptErr, w.now())
		return true, err
	}
	_, err = w.Store.Complete(ctx, claim, result)
	if errors.Is(err, domainsync.ErrLeaseLost) {
		return true, nil
	}
	return true, err
}

func (w Worker) keepLease(ctx context.Context, cancel context.CancelFunc, claim domainsync.Claim, done chan<- error) {
	interval := w.LeaseDuration / 3
	if interval < time.Second {
		interval = time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			done <- nil
			return
		case <-ticker.C:
			if _, err := w.Store.Heartbeat(ctx, claim, w.LeaseDuration); err != nil {
				cancel()
				done <- err
				return
			}
		}
	}
}

func (w Worker) now() time.Time {
	if w.Now != nil {
		return w.Now().UTC()
	}
	return time.Now().UTC()
}

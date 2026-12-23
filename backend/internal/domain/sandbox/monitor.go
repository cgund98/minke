package sandbox

import (
	"context"
	"fmt"
	"sync"
	"time"
)

const (
	probeInterval = 5 * time.Second  // While the runtime is down.
	lookInterval  = 30 * time.Second // For a hint that got lost.
)

// ErrOtherInstance is a kind of unavailable: another daemon answers than the one
// that holds the sandbox.
var ErrOtherInstance = fmt.Errorf("%w: another one answers", ErrUnavailable)

// backend is the runtime with its health.
type backend struct {
	runtime   Runtime
	processes *Processes
	recheck   chan struct{} // Holds one.

	mu     sync.Mutex
	health Health
}

// Health returns whether the runtime answers.
func (b *backend) Health() Health {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.health
}

// setHealth reports whether anything changed.
func (b *backend) setHealth(info Info, err error) bool {
	next := Health{Up: err == nil, Info: info, Since: now()}
	b.mu.Lock()
	defer b.mu.Unlock()
	if err != nil {
		next.Info, next.Reason = b.health.Info, err.Error() // Who it was, while it is away.
	}
	if !b.health.Since.IsZero() && b.health.Up == next.Up && b.health.Info == next.Info {
		return false
	}
	b.health = next
	return true
}

// suspect makes the monitor probe now. It never waits.
func (b *backend) suspect() {
	select {
	case b.recheck <- struct{}{}:
	default:
	}
}

// monitor knows whether the runtime answers, and tells supervisors when to look.
// It changes no sandbox. A start of the API and the end of an outage are the same
// thing to it.
func (s *Service) monitor(ctx context.Context) {
	cause := CauseOutside // Stopped while Minke was not looking.
	for ctx.Err() == nil {
		probeCtx, cancel := context.WithTimeout(ctx, callTimeout)
		info, err := s.backend.runtime.Probe(probeCtx)
		cancel()
		if s.backend.setHealth(info, err) {
			s.feed.changed(s.ids()...)
		}
		if err == nil {
			s.resumeAll(ctx, cause)
			s.follow(ctx)
		} else {
			s.logger.Warn("the sandbox runtime does not answer", "error", err)
		}
		cause = CauseRuntime
		pause(ctx, s.backend.recheck, probeInterval)
	}
}

// follow passes hints on until the connection breaks or somebody suspects that
// the runtime is gone.
func (s *Service) follow(ctx context.Context) {
	ctx, cancel := context.WithCancel(ctx)
	watched := make(chan struct{})
	go func() {
		defer close(watched)
		_ = s.backend.runtime.Watch(ctx, func(id string) {
			if supervisor := s.find(id); supervisor != nil {
				supervisor.hint()
			}
		})
	}()
	defer func() { cancel(); <-watched }()

	tick := time.NewTicker(lookInterval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-watched:
			s.backend.suspect() // Probe at once, without the pause.
			return
		case <-s.backend.recheck:
			s.backend.suspect()
			return
		case <-tick.C:
			for _, supervisor := range s.all() {
				supervisor.hint()
			}
		}
	}
}

// resumeAll sends a resume to every supervisor, and removes orphans. It lists
// before it asks who is known. A sandbox is created after its supervisor starts
// and removed before it ends, so one without a supervisor is never one in the
// making.
func (s *Service) resumeAll(ctx context.Context, cause StopCause) {
	listCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	found, err := s.backend.runtime.List(listCtx, s.owner)
	for _, supervisor := range s.all() {
		// Each waits for its own answer, or an outage of one would hold up all. The
		// monitor is in the group too, so it is never empty here.
		s.background.Go(func() { _ = supervisor.do(ctx, commandResume, cause) }) // Its failure is in the row.
	}
	if err != nil {
		s.logger.Warn("could not list sandboxes", "error", err)
		return
	}
	for _, facts := range found {
		if s.find(facts.Ref.ID) != nil {
			continue
		}
		if err := s.backend.runtime.Remove(listCtx, facts.Ref); err != nil {
			s.logger.Warn("could not remove a sandbox without a session", "sandbox", facts.Ref.ID, "error", err)
		}
	}
}

// pause waits for the time, the signal, or the end of ctx, but at least a second
// unless ctx ends: a runtime that answers Probe and fails the rest must not become
// a hot loop.
func pause(ctx context.Context, wake <-chan struct{}, d time.Duration) {
	select {
	case <-time.After(time.Second):
	case <-ctx.Done():
		return
	}
	select {
	case <-time.After(d - time.Second):
	case <-wake:
	case <-ctx.Done():
	}
}

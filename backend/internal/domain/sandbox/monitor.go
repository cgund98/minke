package sandbox

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"
)

const (
	probeInterval = 5 * time.Second  // While the runtime is down.
	lookInterval  = 30 * time.Second // For a hint that got lost.
	// idleVMTimeout is how long a VM may run without a program or a connection. It gives its
	// memory back only when it stops, and an agent's CLI ends long before.
	idleVMTimeout = 30 * time.Minute
)

// ErrOtherInstance is a kind of unavailable: another daemon answers than the one
// that holds the sandbox.
var ErrOtherInstance = fmt.Errorf("%w: another one answers than the one that has this sandbox", ErrUnavailable)

// backend is a runtime with its health.
type backend struct {
	name      RuntimeName
	runtime   Runtime
	processes *Processes
	// idleTimeout is after how long an unused sandbox stops. 0 for never.
	idleTimeout time.Duration
	recheck     chan struct{} // Holds one.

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
		next.Info = b.health.Info // Who it was, while it is away.
		// People read it.
		next.Reason = strings.TrimPrefix(err.Error(), ErrUnavailable.Error()+": ")
	}
	if !b.health.Since.IsZero() && b.health.Up == next.Up && b.health.Info == next.Info {
		if b.health.Reason == next.Reason {
			return false
		}
		next.Since = b.health.Since // It is still away, only for another reason.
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

// monitor knows whether one runtime answers, and tells the supervisors of its
// sandboxes when to look. It changes no sandbox. A start of the API and the end of an
// outage are the same thing to it.
func (s *Service) monitor(ctx context.Context, b *backend) {
	cause := CauseOutside // Stopped while Minke was not looking.
	for ctx.Err() == nil {
		probeCtx, cancel := context.WithTimeout(ctx, callTimeout)
		info, err := b.runtime.Probe(probeCtx)
		cancel()
		if b.setHealth(info, err) {
			for _, supervisor := range s.allOf(b) {
				s.feed.changed(supervisor.id)
			}
			if err != nil { // Once: somebody without Docker does not want to read it all day.
				s.logger.Warn("the sandbox runtime does not answer", "runtime", b.name, "error", err)
			}
		}
		if err == nil {
			s.resumeAll(ctx, b, cause)
			s.follow(ctx, b)
		}
		cause = CauseRuntime
		pause(ctx, b.recheck, probeInterval)
	}
}

// follow passes hints on until the connection breaks or somebody suspects that
// the runtime is gone.
func (s *Service) follow(ctx context.Context, b *backend) {
	ctx, cancel := context.WithCancel(ctx)
	watched := make(chan struct{})
	go func() {
		defer close(watched)
		_ = b.runtime.Watch(ctx, func(id string) {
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
			b.suspect() // Probe at once, without the pause.
			return
		case <-b.recheck:
			b.suspect()
			return
		case <-tick.C:
			for _, supervisor := range s.allOf(b) {
				supervisor.hint()
			}
		}
	}
}

// resumeAll sends a resume to every supervisor of the runtime, and removes orphans. It
// lists before it asks who is known. A sandbox is created after its supervisor starts
// and removed before it ends, so one without a supervisor is never one in the
// making.
func (s *Service) resumeAll(ctx context.Context, b *backend, cause StopCause) {
	listCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	found, err := b.runtime.List(listCtx, s.owner)
	for _, supervisor := range s.allOf(b) {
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
		if err := b.runtime.Remove(listCtx, facts.Ref); err != nil {
			s.logger.Warn("could not remove a sandbox without a session", "sandbox", facts.Ref.ID, "error", err)
			continue
		}
		if err := b.runtime.RemoveVolumes(listCtx, s.owner, facts.Ref.ID); err != nil {
			s.logger.Warn("could not remove the volumes of a session that is gone", "sandbox", facts.Ref.ID, "error", err)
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

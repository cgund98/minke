package sandbox

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"
)

// supervisor owns the sandbox of one session. Its loop takes one command at a time, and is the
// only way to change the sandbox or its row.
//
// The loop itself does no slow work. It hands the current command to one job, a
// goroutine that it starts, can cancel, and always waits for. So there is never
// more than one job, and a Stop is heard while `pnpm install` runs.
type supervisor struct {
	sessionID  string
	owner      string
	repository Repository
	workspace  SessionWorkspace
	backends   map[RuntimeName]*backend // Never changes.
	feed       *ChangeFeed
	logger     *slog.Logger

	commands chan acceptedCommand   // Unbuffered: received means accepted.
	hints    chan struct{}          // Holds one: "look again".
	gone     chan struct{}          // Closed when the loop has ended, after goneErr is set.
	goneErr  error                  // ErrNoRecord or ErrClosing.
	shown    atomic.Pointer[Record] // The last row, for Status. Never changed in place.

	recovered     chan struct{} // Closed once no process of an earlier Minke is left.
	recoveredOnce sync.Once

	// row has one owner at a time: the job while there is one, else the loop.
	// Nobody else writes it, so it needs no lock and no version.
	row     Record
	deleted bool // Set by the job that deleted the row.
}

type acceptedCommand struct {
	kind    CommandKind
	cause   StopCause   // For commandResume: why a sandbox that ended meanwhile did.
	runtime RuntimeName // For CommandSwitch: where to.
	reply   chan error  // Holds one, so answering never blocks.
}

// job is one command at work or queued, with everybody who waits for its result.
type job struct {
	kind     CommandKind
	cause    StopCause
	runtime  RuntimeName
	waiters  []chan error
	replaced bool                    // Canceled, and unwinding: nobody may join it.
	cancel   context.CancelCauseFunc // Nil until it starts.
	done     chan error              // Holds one.
}

func (j *job) answer(err error) {
	for _, waiter := range j.waiters {
		waiter <- err
	}
}

// loop runs until the sandbox is deleted or ctx ends, which is Minke closing.
func (s *supervisor) loop(ctx context.Context) {
	var current *job
	var queue []*job // Accepted, not started. Never more than three: see accept.
	s.goneErr = ErrNoRecord
	defer func() {
		close(s.gone)
		for _, j := range queue {
			j.answer(s.goneErr)
		}
	}()

	for {
		if current == nil && len(queue) > 0 {
			current, queue = queue[0], queue[1:]
			s.start(ctx, current)
		}

		// A nil channel is never ready. Hints wait until the loop owns the row.
		var done chan error
		var hints chan struct{}
		if current != nil {
			done = current.done
		} else {
			hints = s.hints
		}

		select {
		case c := <-s.commands:
			queue = accept(current, queue, c)
		case err := <-done:
			current.answer(err)
			current = nil
			if s.deleted {
				return
			}
		case <-hints:
			current = &job{kind: commandLook, cause: CauseOutside}
			s.start(ctx, current)
		case <-ctx.Done():
			s.goneErr = ErrClosing
			if current != nil { // Its own context has ended with ctx.
				current.answer(<-current.done)
			}
			return
		}
	}
}

// start gives the row to the job until it sends on done.
func (s *supervisor) start(ctx context.Context, j *job) {
	ctx, j.cancel = context.WithCancelCause(ctx)
	j.done = make(chan error, 1)
	go func() {
		defer j.cancel(nil)
		j.done <- s.perform(ctx, j.kind, j.cause, j.runtime)
	}()
}

// accept places a command among those accepted before it, and returns the new
// queue. It does no I/O and starts nothing, so tests call it directly.
//
// Only a stop, or a resume, is ever waited for; anything else in the way is
// joined or replaced. So the queue holds three at most: resume, stop, start.
func accept(current *job, queue []*job, c acceptedCommand) []*job {
	for {
		last, have := current, commandNone
		if n := len(queue); n > 0 {
			last = queue[n-1]
		}
		if last != nil && !last.replaced {
			have = last.kind
		}
		switch arbitrate(have, c.kind) {
		case joinRunning:
			last.waiters = append(last.waiters, c.reply)
			return queue
		case refuseWhileDeleted:
			c.reply <- ErrDeleting
			return queue
		case replaceRunning:
			if len(queue) > 0 { // It never began. Look at the one before it.
				last.answer(ErrReplaced)
				queue = queue[:len(queue)-1]
				continue
			}
			last.replaced = true
			last.cancel(ErrReplaced) // It unwinds, sends on done, and then c starts.
		}
		return append(queue, &job{kind: c.kind, cause: c.cause, runtime: c.runtime, waiters: []chan error{c.reply}})
	}
}

// do sends a command and waits for its result. When ctx ends, only the waiting
// does: an accepted command belongs to the supervisor, not to the page that sent
// it.
func (s *supervisor) do(ctx context.Context, kind CommandKind, cause StopCause) error {
	return s.send(ctx, acceptedCommand{kind: kind, cause: cause})
}

func (s *supervisor) send(ctx context.Context, c acceptedCommand) error {
	c.reply = make(chan error, 1)
	select {
	case s.commands <- c:
	case <-s.gone:
		return s.goneErr
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case err := <-c.reply:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// hint asks for a look, and never waits. One waiting hint stands for many.
func (s *supervisor) hint() {
	select {
	case s.hints <- struct{}{}:
	default:
	}
}

func (s *supervisor) markRecovered() { s.recoveredOnce.Do(func() { close(s.recovered) }) }

// save stores the row and shows it. It cannot be canceled, only time out: a
// stage must be recorded also when a Stop has just arrived.
func (s *supervisor) save(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), settleTimeout)
	defer cancel()
	err := s.repository.Update(ctx, s.row)
	if err != nil {
		err = fmt.Errorf("save the sandbox's row: %w", err)
	}
	row := s.row // Shown even if storing failed: it is what we know to be true.
	s.shown.Store(&row)
	s.feed.changed(s.sessionID)
	return err
}

func (s *supervisor) ref() Ref {
	return Ref{Owner: s.owner, ID: s.row.ID, Generation: s.row.Generation}
}

// backend is the one that has the sandbox. Only who owns the row may ask.
func (s *supervisor) backend() *backend { return s.backends[s.row.Runtime] }

func now() time.Time { return time.Now().UTC() }

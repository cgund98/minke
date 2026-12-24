package terminal

import (
	"context"
	"crypto/rand"
	"slices"
	"sync"

	"github.com/cgund98/minke/backend/internal/domain/sandbox"
)

// Service holds the terminals of all sessions, in memory only: they end with Minke.
type Service struct {
	sessions  Sessions
	sandboxes Sandboxes

	ctx        context.Context // Ends when Minke closes. Owns every shell's goroutines.
	cancel     context.CancelFunc
	background sync.WaitGroup // Add only under mu, while not closing.

	mu        sync.Mutex // Guards what follows. Never held during I/O or a wait.
	closing   bool
	terminals map[string]map[string]*terminal // By session and ID.
}

type terminal struct {
	Terminal
	// changing holds one, for who starts or closes the shell. Not a mutex, because a
	// start can take long, and a request may be given up.
	changing chan struct{}

	// Guarded by the Service's mu.
	folder string // Where the next shell starts. Empty: the worktree.
	shell  *shell // The last one, also once it has ended: its output is still there.
	// closing means that somebody closes it. Its number is free for the next one.
	closing bool
	closed  bool
}

// NewService returns a Service without terminals.
func NewService(sessions Sessions, sandboxes Sandboxes) *Service {
	ctx, cancel := context.WithCancel(context.Background())
	return &Service{
		sessions: sessions, sandboxes: sandboxes, ctx: ctx, cancel: cancel, terminals: map[string]map[string]*terminal{},
	}
}

// Opened is a terminal with the shell that runs in it.
type Opened struct {
	Terminal
	ShellID string
}

// Open makes the terminal if it is new, and starts a shell in it if none runs.
func (s *Service) Open(ctx context.Context, sessionID, id string, size sandbox.TerminalSize) (Opened, error) {
	if err := s.sessions.CheckExists(ctx, sessionID); err != nil {
		return Opened{}, err
	}
	for {
		found, err := s.findOrAdd(sessionID, id)
		if err != nil {
			return Opened{}, err
		}
		if err := found.lock(ctx); err != nil {
			s.forgetIfEmpty(sessionID, found)
			return Opened{}, err
		}
		s.mu.Lock()
		closed := found.closed
		s.mu.Unlock()
		if closed { // While this waited. The person wants it again.
			found.unlock()
			continue
		}
		opened, err := s.openLocked(ctx, sessionID, found, size)
		found.unlock()
		if err != nil {
			s.forgetIfEmpty(sessionID, found)
		}
		return opened, err
	}
}

func (t *terminal) lock(ctx context.Context) error {
	select {
	case t.changing <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (t *terminal) unlock() { <-t.changing }

func (s *Service) findOrAdd(sessionID, id string) (*terminal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closing {
		return nil, ErrClosing
	}
	all := s.terminals[sessionID]
	if found := all[id]; found != nil {
		return found, nil
	}
	taken := numbers(all)
	if len(taken) >= maxTerminals {
		return nil, ErrTooMany
	}
	number := 1
	for slices.Contains(taken, number) {
		number++
	}
	if all == nil {
		all = map[string]*terminal{}
		s.terminals[sessionID] = all
	}
	all[id] = &terminal{Terminal: Terminal{ID: id, Number: number}, changing: make(chan struct{}, 1)}
	return all[id], nil
}

func numbers(all map[string]*terminal) []int {
	var taken []int
	for _, t := range all {
		if !t.closing {
			taken = append(taken, t.Number)
		}
	}
	return taken
}

// openLocked needs the terminal's lock.
func (s *Service) openLocked(ctx context.Context, sessionID string, t *terminal, size sandbox.TerminalSize) (Opened, error) {
	s.mu.Lock()
	current, folder := t.shell, t.folder
	s.mu.Unlock()
	if current != nil && !current.hasEnded() {
		// It is running, whatever its size.
		_ = current.resize(ctx, size)
		return Opened{t.Terminal, current.id}, nil
	}
	id := rand.Text()
	started, err := s.sandboxes.StartShell(ctx, sessionID, id, folder, size)
	if err != nil {
		return Opened{}, err
	}
	next := newShell(s.ctx, id, started, size)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closing {
		// The end of its sandbox ends it, but somebody has to read until then.
		go func() { next.run() }()
		return Opened{}, ErrClosing
	}
	t.shell = next
	s.background.Go(next.run)
	s.background.Go(func() {
		next.followFolder(func(folder string) {
			s.mu.Lock()
			defer s.mu.Unlock()
			t.folder = folder
		})
	})
	return Opened{t.Terminal, id}, nil
}

// forgetIfEmpty takes back a terminal that never had a shell.
func (s *Service) forgetIfEmpty(sessionID string, t *terminal) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if t.shell == nil && len(t.changing) == 0 && s.terminals[sessionID][t.ID] == t {
		s.forgetLocked(sessionID, t)
	}
}

func (s *Service) forgetLocked(sessionID string, t *terminal) {
	t.closed = true
	delete(s.terminals[sessionID], t.ID)
	if len(s.terminals[sessionID]) == 0 {
		delete(s.terminals, sessionID)
	}
}

// find returns a shell, which may have ended, but not one that was replaced.
func (s *Service) find(sessionID, id, shellID string) (*shell, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if t := s.terminals[sessionID][id]; t != nil && t.shell != nil && t.shell.id == shellID {
		return t.shell, nil
	}
	return nil, ErrNoShell
}

// Attach shows a shell in a window: its recent output, and all that follows. The window
// that showed it before gets no more. The caller must close it.
func (s *Service) Attach(ctx context.Context, sessionID, id, shellID string) (*Window, error) {
	found, err := s.find(sessionID, id, shellID)
	if err != nil {
		return nil, err
	}
	window := found.attach()
	if window.partial {
		found.redraw(ctx)
	}
	return window, nil
}

// Write types into a shell.
func (s *Service) Write(sessionID, id, shellID string, data []byte) error {
	found, err := s.find(sessionID, id, shellID)
	if err != nil {
		return err
	}
	return found.write(data)
}

// Resize changes the size of a shell's terminal.
func (s *Service) Resize(ctx context.Context, sessionID, id, shellID string, size sandbox.TerminalSize) error {
	found, err := s.find(sessionID, id, shellID)
	if err != nil {
		return err
	}
	return found.resize(ctx, size)
}

// Drawn notes how much of the output the window has drawn.
func (s *Service) Drawn(sessionID, id, shellID string, position int64) error {
	found, err := s.find(sessionID, id, shellID)
	if err != nil {
		return err
	}
	found.drawnUntil(position)
	return nil
}

// Close ends the shell and all that it started, and forgets the terminal. Closing one
// that is not there succeeds.
func (s *Service) Close(ctx context.Context, sessionID, id string) (err error) {
	s.mu.Lock()
	found := s.terminals[sessionID][id]
	if found != nil {
		found.closing = true
	}
	s.mu.Unlock()
	if found == nil {
		return nil
	}
	defer func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		found.closing = err == nil
	}()
	if err := found.lock(ctx); err != nil {
		return err
	}
	defer found.unlock()
	s.mu.Lock()
	current := found.shell
	s.mu.Unlock()
	if current != nil && !current.hasEnded() {
		// A window that draws slowly must not hold it up.
		current.takeWindow()
		current.closing.Store(true)
		// Not the request's end: the tab is gone, and nobody would try again.
		killCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), killTimeout)
		defer cancel()
		if err := current.Kill(killCtx, closeGrace); err != nil {
			current.closing.Store(false)
			return err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !found.closed {
		s.forgetLocked(sessionID, found)
	}
	return nil
}

func (s *shell) takeWindow() {
	s.mu.Lock()
	window := s.window
	s.mu.Unlock()
	if window != nil {
		s.detach(window, EndExited)
	}
}

// List returns a session's terminals, by number.
func (s *Service) List(sessionID string) []Terminal {
	s.mu.Lock()
	defer s.mu.Unlock()
	var list []Terminal
	for _, t := range s.terminals[sessionID] {
		if t.shell != nil && !t.closing {
			list = append(list, t.Terminal)
		}
	}
	slices.SortFunc(list, func(a, b Terminal) int { return a.Number - b.Number })
	return list
}

// RunningCommands counts, by session, the shells that run a command. One that does not
// answer counts too: asking once too often is better than cutting something off.
func (s *Service) RunningCommands(ctx context.Context) map[string]int {
	s.mu.Lock()
	shells := map[*shell]string{}
	for sessionID, all := range s.terminals {
		for _, t := range all {
			if t.shell != nil && !t.shell.hasEnded() {
				shells[t.shell] = sessionID
			}
		}
	}
	s.mu.Unlock()

	ctx, cancel := context.WithTimeout(ctx, askTimeout)
	defer cancel()
	var asked sync.WaitGroup
	var mu sync.Mutex
	running := map[string]int{}
	for shell, sessionID := range shells {
		asked.Go(func() {
			if runs, err := shell.RunsCommand(ctx); (runs || err != nil) && !shell.hasEnded() {
				mu.Lock()
				defer mu.Unlock()
				running[sessionID]++
			}
		})
	}
	asked.Wait()
	return running
}

// Forget drops the terminals of a session that is deleted. Its sandbox has ended them.
func (s *Service) Forget(sessionID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, t := range s.terminals[sessionID] {
		t.closed = true
	}
	delete(s.terminals, sessionID)
}

// Refuse lets no new shell start.
func (s *Service) Refuse() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closing = true
}

// Shutdown ends all goroutines. Call it once the sandboxes have ended the shells.
func (s *Service) Shutdown() {
	s.Refuse()
	s.cancel()
	s.background.Wait()
}

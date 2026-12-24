package worktree

import "sync"

// Turns lets an agent and Git take turns in a worktree: a commit must not catch half
// an edit. It is only in memory, because after a crash nobody has a turn. Reading
// needs none.
type Turns struct {
	mu      sync.Mutex
	holders map[string]holder
	blocked map[string]bool

	gitEnded, agentEnded func(sessionID string)
}

type holder int

const (
	heldByAgent holder = iota + 1
	heldByGit
)

// NewTurns returns Turns that nobody has.
func NewTurns() *Turns {
	nothing := func(string) {}
	return &Turns{holders: map[string]holder{}, blocked: map[string]bool{}, gitEnded: nothing, agentEnded: nothing}
}

// WhenEnded sets what to call when a Git step or an agent has given its turn back.
// Neither function may wait. Call it before the first turn.
func (t *Turns) WhenEnded(git, agent func(sessionID string)) { t.gitEnded, t.agentEnded = git, agent }

// TakeForAgent returns false while a Git step runs, or the turns are blocked. Taking it again does nothing.
func (t *Turns) TakeForAgent(sessionID string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.holders[sessionID] == heldByGit || t.blocked[sessionID] && t.holders[sessionID] != heldByAgent {
		return false
	}
	t.holders[sessionID] = heldByAgent
	return true
}

// EndForAgent gives the agent's turn back, if it has one.
func (t *Turns) EndForAgent(sessionID string) {
	t.mu.Lock()
	held := t.holders[sessionID] == heldByAgent
	if held {
		delete(t.holders, sessionID)
	}
	t.mu.Unlock()
	if held {
		t.agentEnded(sessionID)
	}
}

// TakeForGit returns false while the agent works, or another step runs. Otherwise the
// caller has to call end, once.
func (t *Turns) TakeForGit(sessionID string) (end func(), ok bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.holders[sessionID] != 0 || t.blocked[sessionID] {
		return nil, false
	}
	t.holders[sessionID] = heldByGit
	return func() {
		t.mu.Lock()
		delete(t.holders, sessionID)
		t.mu.Unlock()
		t.gitEnded(sessionID)
	}, true
}

// AgentWorks says whether the agent has the turn.
func (t *Turns) AgentWorks(sessionID string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.holders[sessionID] == heldByAgent
}

// Block keeps new turns from beginning while a worktree is deleted or restored. It
// returns false while a Git step runs, or when they are blocked already. An agent keeps
// its turn: the caller stops it. Otherwise the caller has to call unblock, once.
func (t *Turns) Block(sessionID string) (unblock func(), ok bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.holders[sessionID] == heldByGit || t.blocked[sessionID] {
		return nil, false
	}
	t.blocked[sessionID] = true
	return func() {
		t.mu.Lock()
		delete(t.blocked, sessionID)
		t.mu.Unlock()
		t.gitEnded(sessionID) // An agent may wait for its turn.
	}, true
}

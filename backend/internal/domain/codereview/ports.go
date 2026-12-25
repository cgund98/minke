package codereview

import (
	"context"

	"github.com/cgund98/minke/backend/internal/domain/agent"
	"github.com/cgund98/minke/backend/internal/domain/branch"
	"github.com/cgund98/minke/backend/internal/domain/worktree"
)

// ReviewHost is where code reviews live. What it cannot answer is an *UnavailableError,
// and what it refuses a *RefusedError.
type ReviewHost interface {
	// Name is what people call it.
	Name() string
	Reference(number int) string
	// Find says which project the origin of a repository is.
	Find(ctx context.Context, repository string) (Project, error)
	// List returns the code reviews of each branch, and those with the numbers. slow means
	// that the host wants to be asked less.
	List(ctx context.Context, project Project, wanted []Wanted) (found [][]Review, slow bool, err error)
	// Read returns one with its checks and remarks.
	Read(ctx context.Context, project Project, number int) (Review, error)
	Create(ctx context.Context, project Project, review NewReview) (number int, err error)
	Retarget(ctx context.Context, project Project, number int, base string) error
	// Log returns the end of what a check wrote.
	Log(ctx context.Context, project Project, logID string) (string, error)
	// Template returns what the project wants a description to look like, or "". It is short
	// enough for an argument of a program.
	Template(folder string) (string, error)
}

// Wanted is what to look for: a branch's code reviews, and a known one.
type Wanted struct {
	Branch string
	Number int // 0 for none.
}

// NewReview is what to open.
type NewReview struct {
	Title, Body, Branch, Base string
	Draft                     bool
}

// Stored is what Minke remembers about a session's code review.
type Stored struct {
	Number int
	Status Status // Only StatusMerged and StatusClosed are remembered.
	// Retarget means that the source branch was changed, and the code review has to follow
	// with the next push.
	Retarget bool
	// Sent has the message that each item was sent with.
	Sent map[string]agent.MessageID
}

// Repository keeps it.
type Repository interface {
	GetByID(ctx context.Context, sessionID string) (Stored, error)
	UpdateReview(ctx context.Context, sessionID string, number int, status Status) error
	ClearRetarget(ctx context.Context, sessionID string) error
	AddSent(ctx context.Context, sessionID string, message agent.MessageID, items []string) error
	RemoveSent(ctx context.Context, sessionID string, message agent.MessageID) error
}

// Sessions lists the sessions to follow, without archived ones.
type Sessions interface {
	GetByID(ctx context.Context, sessionID string) (worktree.Worktree, error)
	List(ctx context.Context) ([]worktree.Worktree, error)
}

// Branches is the branch.Service.
type Branches interface {
	Get(ctx context.Context, sessionID string) (branch.State, error)
	Position(ctx context.Context, sessionID string) (branch.Position, error)
	// HostSaw tells where the host says that origin's branch is.
	HostSaw(sessionID, commit string, again bool)
	// HostSawBase tells where it says that the source branch is.
	HostSawBase(sessionID, commit string)
}

// Chats sends messages to the agents.
type Chats interface {
	Send(ctx context.Context, sessionID string, m agent.Message) error
}

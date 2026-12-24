package codereview

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/cgund98/minke/backend/internal/domain/agent"
	"github.com/cgund98/minke/backend/internal/domain/branch"
	"github.com/cgund98/minke/backend/internal/domain/events"
	"github.com/cgund98/minke/backend/internal/domain/keyedlocks"
	"github.com/cgund98/minke/backend/internal/domain/worktree"
)

// askTimeout is for all that one look at a host takes.
const askTimeout = 45 * time.Second

// Service follows the code reviews of all sessions while a window is open.
type Service struct {
	host       ReviewHost
	repository Repository
	sessions   Sessions
	branches   Branches
	chats      Chats
	bus        *events.Bus
	logger     *slog.Logger

	ctx        context.Context // Ends when Minke closes. Owns every goroutine.
	cancel     context.CancelFunc
	background sync.WaitGroup
	// asking lets one question about a repository be answered at a time, so that an older
	// answer never comes last.
	asking keyedlocks.Locks
	// sending is per session, so that the same feedback is not sent twice.
	sending keyedlocks.Locks

	mu           sync.Mutex // Guards what follows. Never held during I/O or a wait.
	closing      bool
	followed     map[string]*followed
	repositories map[string]*schedule
}

// followed is what is known about one session's code review.
type followed struct {
	availability Availability
	hint         string
	checkedAt    time.Time
	askedAt      time.Time // For a person.
	pushedAt     time.Time
	review       *Review
	isCurrent    bool // The review is at the commit that origin has.
	problem      string
	busy         string
	summary      *Summary
}

// Options is what a Service needs.
type Options struct {
	Host       ReviewHost
	Repository Repository
	Sessions   Sessions
	Branches   Branches
	Chats      Chats
	Bus        *events.Bus
	Logger     *slog.Logger
}

// NewService returns a Service. Start lets it follow.
func NewService(opts Options) *Service {
	ctx, cancel := context.WithCancel(context.Background())
	return &Service{
		host: opts.Host, repository: opts.Repository, sessions: opts.Sessions, branches: opts.Branches, chats: opts.Chats,
		bus: opts.Bus, logger: opts.Logger, ctx: ctx, cancel: cancel,
		followed: map[string]*followed{}, repositories: map[string]*schedule{},
	}
}

// Start restores what is remembered, and follows from then on.
func (s *Service) Start(ctx context.Context) error {
	all, err := s.sessions.List(ctx)
	if err != nil {
		return err
	}
	for _, w := range all {
		stored, err := s.repository.GetByID(ctx, w.SessionID)
		if err != nil {
			return err
		}
		if stored.Number != 0 && stored.Status != "" {
			s.change(w.SessionID, stored.Sent, func(f *followed) {
				f.review = &Review{Number: stored.Number, Reference: s.host.Reference(stored.Number), Status: stored.Status}
			})
		}
	}
	s.start(s.follow)
	return nil
}

func (s *Service) start(f func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.closing {
		s.background.Go(f)
	}
}

// Close ends every question under way.
func (s *Service) Close() {
	s.mu.Lock()
	s.closing = true
	s.mu.Unlock()
	s.cancel()
	s.background.Wait()
}

// Summary returns what was last found out, or nil. It never waits.
func (s *Service) Summary(sessionID string) *Summary {
	s.mu.Lock()
	defer s.mu.Unlock()
	if f := s.followed[sessionID]; f != nil {
		return f.summary
	}
	return nil
}

// change publishes under the lock, so that no window gets an older state last.
func (s *Service) change(sessionID string, sent map[string]agent.MessageID, apply func(*followed)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.followed[sessionID]
	if f == nil {
		f = &followed{}
		s.followed[sessionID] = f
	}
	before := *f
	apply(f)
	f.summary = summarize(f.review, f.isCurrent, sent)
	same := reflect.DeepEqual(before.review, f.review) && reflect.DeepEqual(before.summary, f.summary) &&
		before.availability == f.availability && before.isCurrent == f.isCurrent && before.problem == f.problem && before.busy == f.busy
	if !same {
		s.bus.Publish(NewChanged(sessionID, f.summary))
	}
}

func (s *Service) known(sessionID string) followed {
	s.mu.Lock()
	defer s.mu.Unlock()
	if f := s.followed[sessionID]; f != nil {
		return *f
	}
	return followed{}
}

// Get returns the code review of a session. With ask, the host is asked first, unless it
// just was.
func (s *Service) Get(ctx context.Context, sessionID string, ask bool) (State, error) {
	w, err := s.sessions.GetByID(ctx, sessionID)
	if err != nil {
		return State{}, err
	}
	known := s.known(sessionID)
	if known.availability == "" || ask && time.Since(known.askedAt) > askAgain {
		if err := s.look(ctx, w.Repository, []worktree.Worktree{w}, true); err != nil {
			return State{}, err
		}
	}
	return s.describe(ctx, w)
}

func (s *Service) describe(ctx context.Context, w worktree.Worktree) (State, error) {
	current, err := s.branches.Get(ctx, w.SessionID)
	if err != nil {
		return State{}, err
	}
	stored, err := s.repository.GetByID(ctx, w.SessionID)
	if err != nil {
		return State{}, err
	}
	f := s.known(w.SessionID)
	state := State{
		Availability: f.availability, Hint: f.hint, Host: s.host.Name(), CheckedAt: f.checkedAt, Review: f.review,
		BaseMissing: !current.BaseOnOrigin, Problem: f.problem, Busy: f.busy,
	}
	if f.review != nil {
		review, isCurrent := *f.review, f.review.Head == current.Origin
		if !isCurrent {
			review.NeedsRebase = NeedsRebaseNot // It was said of another commit.
		}
		state.Review = &review
		state.Checks = countChecks(review, isCurrent, f.pushedAt, time.Now())
		state.Feedback = feedbackOf(review, isCurrent, stored.Sent)
		if stored.Retarget && review.Status == StatusOpen && review.Base != current.Base {
			state.Retargets = current.Base
		}
	}
	if f.review == nil || f.review.Status == StatusClosed {
		template, err := s.host.Template(w.Folder)
		if err != nil {
			s.logger.Warn("could not read the template of a code review", "session", w.SessionID, "error", err)
		}
		state.Draft = draftText(current.Commits, template)
	}
	return state, nil
}

func (s *Service) setBusy(sessionID string, sent map[string]agent.MessageID, words string) {
	s.change(sessionID, sent, func(f *followed) { f.busy = words })
}

// Create opens a code review for exactly the commit that was on the screen. If the host
// has one already, that one is shown.
func (s *Service) Create(ctx context.Context, sessionID string, text Text, draft bool, expected branch.Expected) (State, error) {
	if strings.TrimSpace(text.Title) == "" {
		return State{}, &branch.ImpossibleError{Message: "A code review needs a title."}
	}
	w, err := s.sessions.GetByID(ctx, sessionID)
	if err != nil {
		return State{}, err
	}
	current, err := s.branches.Get(ctx, sessionID)
	if err != nil {
		return State{}, err
	}
	if err := checkCreate(current, expected); err != nil {
		return State{}, err
	}
	// What the host does is not undone when the window closes.
	ctx, cancel := s.outliving(ctx)
	defer cancel()
	project, err := s.host.Find(ctx, w.Repository)
	if err != nil {
		return State{}, err
	}
	stored, err := s.repository.GetByID(ctx, sessionID)
	if err != nil {
		return State{}, err
	}
	if err := s.create(ctx, w, project, stored, NewReview{
		Title: strings.TrimSpace(text.Title), Body: strings.TrimSpace(text.Body), Branch: w.Branch, Base: current.Base, Draft: draft,
	}); err != nil {
		return State{}, err
	}
	return s.describe(ctx, w)
}

// outliving returns a context that ends with Minke, and not with the request.
func (s *Service) outliving(ctx context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), askTimeout)
	stop := context.AfterFunc(s.ctx, cancel)
	return ctx, func() { stop(); cancel() }
}

func checkCreate(current branch.State, expected branch.Expected) error {
	switch {
	case current.Blocked != "":
		return &branch.ImpossibleError{Message: current.Blocked}
	case current.Head != expected.Head || current.Origin != expected.Origin:
		return branch.ErrBranchChanged
	case current.Paused != nil:
		return &branch.ImpossibleError{Message: "A rebase is paused. Finish or cancel it first."}
	case len(current.Theirs) > 0:
		return &branch.ImpossibleError{Message: "Somebody else has pushed to this branch. Bring that in first."}
	case len(current.Files) > 0 || current.Head != current.Origin:
		return &branch.ImpossibleError{Message: "Commit and push everything first."}
	case len(current.Commits) == 0:
		return &branch.ImpossibleError{Message: "The branch has no commits of its own."}
	case !current.BaseOnOrigin:
		return &branch.ImpossibleError{Message: "`" + current.Base + "` is not on origin yet."}
	}
	return nil
}

func (s *Service) create(ctx context.Context, w worktree.Worktree, project Project, stored Stored, review NewReview) error {
	defer s.asking.Lock(w.Repository)()
	s.setBusy(w.SessionID, stored.Sent, "Creating the code review")
	defer s.setBusy(w.SessionID, stored.Sent, "")
	number, err := s.host.Create(ctx, project, review)
	var refused *RefusedError
	if errors.As(err, &refused) {
		// It may be there already, such as after a crash.
		if lookErr := s.ask(ctx, w.Repository, []worktree.Worktree{w}, true); lookErr != nil {
			return errors.Join(err, lookErr)
		}
		if known := s.known(w.SessionID); known.review != nil && known.review.Status == StatusOpen {
			return nil
		}
	}
	if err != nil {
		return err
	}
	if err := s.repository.UpdateReview(ctx, w.SessionID, number, ""); err != nil {
		return err
	}
	created, err := s.host.Read(ctx, project, number)
	if err != nil {
		s.logger.Warn("could not read a new code review", "session", w.SessionID, "error", err)
		created = Review{Number: number, Reference: s.host.Reference(number), Title: review.Title, Draft: review.Draft, Base: review.Base, Status: StatusOpen, Decision: DecisionNone}
	}
	s.change(w.SessionID, stored.Sent, func(f *followed) {
		f.review, f.isCurrent, f.pushedAt, f.checkedAt = &created, true, time.Now(), time.Now()
	})
	s.soon(w.Repository)
	return nil
}

// SendFeedback sends items to the agent, in the words of the host.
func (s *Service) SendFeedback(ctx context.Context, sessionID string, message agent.MessageID, ids []string) (State, error) {
	defer s.sending.Lock(sessionID)()
	w, err := s.sessions.GetByID(ctx, sessionID)
	if err != nil {
		return State{}, err
	}
	state, err := s.describe(ctx, w)
	if err != nil {
		return State{}, err
	}
	if state.Review == nil || state.Review.Status != StatusOpen {
		return State{}, ErrNoReview
	}
	var picked []FeedbackItem
	for _, id := range ids {
		for _, item := range state.Feedback {
			// The same message again is a request that was repeated.
			if item.ID == id && (!item.Sent || item.message == message) {
				picked = append(picked, item)
			}
		}
	}
	if len(picked) != len(ids) {
		return State{}, ErrReviewChanged
	}
	ctx, cancel := s.outliving(ctx)
	defer cancel()
	m := agent.Message{ID: message, Text: "Address this feedback on review " + state.Review.Reference}
	for _, item := range picked {
		m.Feedback = append(m.Feedback, s.toFeedback(ctx, w, item))
	}
	// First the message. A crash in between shows the items as new again, which is
	// harmless; the reverse would hide them.
	if err := s.chats.Send(ctx, sessionID, m); err != nil {
		return State{}, err
	}
	if err := s.repository.AddSent(ctx, sessionID, message, ids); err != nil {
		return State{}, err
	}
	if err := s.refreshSent(ctx, sessionID); err != nil {
		return State{}, err
	}
	return s.describe(ctx, w)
}

func (s *Service) refreshSent(ctx context.Context, sessionID string) error {
	stored, err := s.repository.GetByID(ctx, sessionID)
	if err == nil {
		s.change(sessionID, stored.Sent, func(*followed) {})
	}
	return err
}

func (s *Service) toFeedback(ctx context.Context, w worktree.Worktree, item FeedbackItem) agent.Feedback {
	feedback := agent.Feedback{Kind: "comment", From: item.From, File: item.File, Line: item.Line, Text: item.Text}
	if !item.Check {
		return feedback
	}
	feedback.Kind = "check"
	if item.logID != "" {
		project, err := s.host.Find(ctx, w.Repository)
		var log string
		if err == nil {
			log, err = s.host.Log(ctx, project, item.logID)
		}
		if err == nil {
			feedback.Output = log
		} else {
			s.logger.Warn("could not read the log of a check", "session", w.SessionID, "error", err)
		}
	}
	if feedback.Output == "" && item.url != "" {
		feedback.Text = strings.TrimSpace(feedback.Text + "\n" + item.url)
	}
	return feedback
}

// Withdrawn means that a message was taken back before the agent had it.
func (s *Service) Withdrawn(ctx context.Context, sessionID string, message agent.MessageID) {
	err := s.repository.RemoveSent(ctx, sessionID, message)
	if err == nil {
		err = s.refreshSent(ctx, sessionID)
	}
	if err != nil {
		s.logger.Error("could not show feedback as new again", "session", sessionID, "error", err)
	}
}

// Pushed is for the end of a push. It does not wait.
func (s *Service) Pushed(sessionID string) {
	s.mu.Lock()
	f := s.followed[sessionID]
	if f == nil {
		f = &followed{}
		s.followed[sessionID] = f
	}
	f.pushedAt = time.Now()
	s.mu.Unlock()
	s.start(func() {
		ctx, cancel := context.WithTimeout(s.ctx, askTimeout)
		defer cancel()
		w, err := s.sessions.GetByID(ctx, sessionID)
		if err != nil {
			return
		}
		if err := s.look(ctx, w.Repository, []worktree.Worktree{w}, true); err != nil {
			s.logger.Info("could not look at a code review after a push", "session", sessionID, "error", err)
		}
		if err := s.retarget(ctx, w); err != nil {
			s.logger.Warn("could not point a code review at another branch", "session", sessionID, "error", err)
		}
		s.soon(w.Repository)
	})
}

// SourceChanged is for a branch with another source branch and nothing to push, so that no
// push tells the host. It does not wait.
func (s *Service) SourceChanged(sessionID string) {
	s.start(func() {
		if _, err := s.Retarget(s.ctx, sessionID); err != nil {
			s.logger.Warn("could not point a code review at another branch", "session", sessionID, "error", err)
		}
	})
}

// Retarget tries again to point the code review at the source branch.
func (s *Service) Retarget(ctx context.Context, sessionID string) (State, error) {
	w, err := s.sessions.GetByID(ctx, sessionID)
	if err != nil {
		return State{}, err
	}
	ctx, cancel := s.outliving(ctx)
	defer cancel()
	if err := s.retarget(ctx, w); err != nil {
		return State{}, err
	}
	return s.describe(ctx, w)
}

// retarget lets the code review follow a source branch that was changed here. One that
// somebody has pointed elsewhere on the host is left alone.
func (s *Service) retarget(ctx context.Context, w worktree.Worktree) error {
	defer s.asking.Lock(w.Repository)()
	stored, err := s.repository.GetByID(ctx, w.SessionID)
	if err != nil || !stored.Retarget {
		return err
	}
	review := s.known(w.SessionID).review
	if review == nil {
		return nil // Not found yet. The next push tries again.
	}
	if review.Status == StatusOpen && review.Base != w.BaseBranch {
		project, err := s.host.Find(ctx, w.Repository)
		if err == nil {
			err = s.host.Retarget(ctx, project, review.Number, w.BaseBranch)
		}
		if err != nil {
			s.change(w.SessionID, stored.Sent, func(f *followed) {
				f.problem = fmt.Sprintf("Review %s still goes into %s: %s", review.Reference, review.Base, err)
			})
			return err
		}
	}
	if err := s.repository.ClearRetarget(ctx, w.SessionID); err != nil {
		return err
	}
	s.change(w.SessionID, stored.Sent, func(f *followed) {
		f.problem = ""
		if f.review != nil {
			changed := *f.review
			changed.Base = w.BaseBranch
			f.review = &changed
		}
	})
	return nil
}

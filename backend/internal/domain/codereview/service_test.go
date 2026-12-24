package codereview

import (
	"context"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/internal/domain/agent"
	"github.com/cgund98/minke/backend/internal/domain/branch"
	"github.com/cgund98/minke/backend/internal/domain/events"
	"github.com/cgund98/minke/backend/internal/domain/worktree"
)

// world is the host, the branch, the row, and the chat of one session.
type world struct {
	mu        sync.Mutex
	state     branch.State
	held      []string
	stored    Stored
	reviews   []Review
	slow      bool
	fail      map[string]error
	calls     []string
	saw       []string
	sawBase   []string
	created   []NewReview
	retargets []string
	sent      []agent.Message
}

var one = worktree.Worktree{SessionID: "s1", Repository: "/work", Folder: "/work/one", State: worktree.StateCreated, Branch: "one", BaseBranch: "main"}

// pushed is a branch with everything on origin at commit c1.
func pushed() branch.State {
	return branch.State{Name: "one", Base: "main", Snapshot: branch.Snapshot{
		Head: "c1", Origin: "c1", BaseOnOrigin: true,
		Commits: []branch.Commit{{SHA: "c1", Message: branch.Message{Subject: "Second"}}, {SHA: "c0", Message: branch.Message{Subject: "First", Body: "It was slow."}}},
	}}
}

func open(number int) Review {
	return Review{Number: number, Reference: "#1", Title: "First", Base: "main", Head: "c1", Status: StatusOpen, Decision: DecisionNone, Version: "1"}
}

func newWorld(reviews ...Review) *world {
	return &world{state: pushed(), held: []string{"c0", "c1"}, reviews: reviews, fail: map[string]error{}, stored: Stored{Sent: map[string]agent.MessageID{}}}
}

func (w *world) start(t *testing.T, bus *events.Bus) *Service {
	t.Helper()
	s := NewService(Options{Host: w, Repository: storedRows{w}, Sessions: sessionRows{w}, Branches: branchStates{w}, Chats: w, Bus: bus, Logger: slog.New(slog.DiscardHandler)})
	require.NoError(t, s.Start(t.Context()))
	t.Cleanup(s.Close)
	return s
}

func (w *world) change(f func()) {
	w.mu.Lock()
	defer w.mu.Unlock()
	f()
}

func (w *world) call(name string) error {
	w.calls = append(w.calls, name)
	return w.fail[name]
}

func (w *world) count(name string) (n int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, call := range w.calls {
		if call == name {
			n++
		}
	}
	return n
}

func (w *world) Name() string                    { return "Host" }
func (w *world) Reference(int) string            { return "#1" }
func (w *world) Template(string) (string, error) { return "", nil }

func (w *world) Find(context.Context, string) (Project, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return Project{Name: "app"}, w.call("find")
}

func (w *world) List(_ context.Context, _ Project, wanted []Wanted) ([][]Review, bool, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.Repeat([][]Review{w.reviews}, len(wanted)), w.slow, w.call("list")
}

func (w *world) Read(_ context.Context, _ Project, number int) (Review, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	i := slices.IndexFunc(w.reviews, func(r Review) bool { return r.Number == number })
	return w.reviews[i], w.call("read")
}

func (w *world) Create(_ context.Context, _ Project, review NewReview) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.created = append(w.created, review)
	if err := w.call("create"); err != nil {
		return 0, err
	}
	w.reviews = append(w.reviews, open(7))
	return 7, nil
}

func (w *world) Retarget(_ context.Context, _ Project, _ int, base string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.retargets = append(w.retargets, base)
	return w.call("retarget")
}

func (w *world) Log(context.Context, Project, string) (string, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return "the log", w.call("log")
}

func (w *world) UpdateReview(_ context.Context, _ string, number int, status Status) error {
	w.change(func() { w.stored.Number, w.stored.Status = number, status })
	return nil
}

func (w *world) ClearRetarget(context.Context, string) error {
	w.change(func() { w.stored.Retarget = false })
	return nil
}

func (w *world) AddSent(_ context.Context, _ string, message agent.MessageID, items []string) error {
	w.change(func() {
		for _, item := range items {
			w.stored.Sent[item] = message
		}
	})
	return nil
}

func (w *world) RemoveSent(_ context.Context, _ string, message agent.MessageID) error {
	w.change(func() {
		maps.DeleteFunc(w.stored.Sent, func(_ string, m agent.MessageID) bool { return m == message })
	})
	return nil
}

func (w *world) Position(context.Context, string) (branch.Position, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return branch.Position{Origin: w.state.Origin, Held: w.held}, nil
}

func (w *world) HostSaw(_, commit string, _ bool) {
	w.change(func() { w.saw = append(w.saw, commit) })
}

func (w *world) HostSawBase(_, commit string) {
	w.change(func() { w.sawBase = append(w.sawBase, commit) })
}

func (w *world) Send(_ context.Context, _ string, m agent.Message) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.sent = append(w.sent, m)
	return w.call("send")
}

// Three interfaces have methods with the same names.
type (
	storedRows   struct{ *world }
	sessionRows  struct{ *world }
	branchStates struct{ *world }
)

func (r storedRows) GetByID(context.Context, string) (Stored, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	stored := r.stored
	stored.Sent = maps.Clone(r.stored.Sent)
	return stored, nil
}

func (sessionRows) GetByID(context.Context, string) (worktree.Worktree, error) { return one, nil }

func (sessionRows) List(context.Context) ([]worktree.Worktree, error) {
	return []worktree.Worktree{one}, nil
}

func (b branchStates) Get(context.Context, string) (branch.State, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.state, nil
}

func get(t *testing.T, s *Service) State {
	t.Helper()
	state, err := s.Get(t.Context(), "s1", true)
	require.NoError(t, err)
	return state
}

func TestWhichCodeReviewCounts(t *testing.T) {
	with := func(number int, status Status, head string) Review {
		return Review{Number: number, Status: status, Head: head}
	}
	for name, test := range map[string]struct {
		found []Review
		known int
		want  int
	}{
		"none":                                {},
		"the newest open one":                 {found: []Review{with(1, StatusOpen, "x"), with(3, StatusOpen, "x"), with(4, StatusMerged, "c1")}, want: 3},
		"the known one, also when it is over": {found: []Review{with(1, StatusClosed, "x"), with(2, StatusMerged, "c1")}, known: 1, want: 1},
		"one that ended with our commit":      {found: []Review{with(2, StatusMerged, "c1")}, want: 2},
		"an old one with a reused name":       {found: []Review{with(2, StatusMerged, "x")}},
	} {
		t.Run(name, func(t *testing.T) {
			got := choose(test.found, test.known, []string{"c0", "c1"})
			if test.want == 0 {
				assert.Nil(t, got)
				return
			}
			require.NotNil(t, got)
			assert.Equal(t, test.want, got.Number)
		})
	}
}

func TestWhatIsNew(t *testing.T) {
	at := func(minute int) time.Time { return time.Date(2026, 1, 1, 0, minute, 0, 0, time.UTC) }
	review := open(1)
	review.Remarks = []Remark{
		{ID: "first", Kind: RemarkOnCode, At: at(1), Began: at(1)},
		{ID: "reply", Kind: RemarkOnCode, At: at(9), Began: at(1), Reply: true},
		{ID: "own reply", Kind: RemarkOnCode, At: at(9), Began: at(1), Reply: true, Own: true},
		{ID: "own", Kind: RemarkOnCode, At: at(2), Own: true},
		{ID: "resolved", Kind: RemarkOnCode, At: at(2), Resolved: true},
		{ID: "summary", Kind: RemarkSummary, At: at(3), Text: "Close."},
		{ID: "empty summary", Kind: RemarkSummary, At: at(3)},
		{ID: "own summary", Kind: RemarkSummary, At: at(3), Text: "x", Own: true},
		{ID: "bot's summary", Kind: RemarkSummary, At: at(4), Text: "x", Bot: true},
		{ID: "general", Kind: RemarkGeneral, At: at(5), Outside: true},
		{ID: "bot", Kind: RemarkGeneral, At: at(5), Bot: true},
		{ID: "sent", Kind: RemarkOnCode, At: at(6), Resolved: true},
	}
	review.Checks = []Check{{ID: "failed", Status: CheckFailed, At: at(7)}, {ID: "passed", Status: CheckPassed}}
	ids := func(current bool) (list []string) {
		for _, item := range feedbackOf(review, current, map[string]agent.MessageID{"sent": "m1"}) {
			list = append(list, item.ID)
		}
		return list
	}
	assert.Equal(t, []string{"first", "reply", "own", "summary", "bot's summary", "general", "sent", "failed"}, ids(true))
	assert.NotContains(t, ids(false), "failed", "it is about an older commit")
	review.Status = StatusMerged
	assert.Equal(t, []string{"sent"}, ids(true), "nobody waits for an answer any more")
}

func TestAnOlderHeadSaysNothingAboutTheNewOne(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		review := open(1)
		review.Head, review.BaseHead, review.NeedsRebase = "c0", "m2", NeedsRebaseConflicts
		review.Checks = []Check{{ID: "1", Status: CheckPassed}}
		w := newWorld(review)
		state := get(t, w.start(t, events.NewBus()))
		assert.Equal(t, CheckCounts{Waiting: true}, state.Checks)
		assert.Empty(t, state.Review.NeedsRebase)
		assert.Equal(t, []string{"c0"}, w.saw, "the branch decides whether that is news")
		assert.Equal(t, []string{"m2"}, w.sawBase)
	})
}

func TestHowOftenTheHostIsAsked(t *testing.T) {
	running := open(1)
	running.Checks = []Check{{ID: "1", Status: CheckRunning}}
	merged := open(1)
	merged.Status = StatusMerged
	for name, test := range map[string]struct {
		world   *world
		nobody  bool
		seconds int
		most    int
		least   int
	}{
		"nobody looks":           {world: newWorld(open(1)), nobody: true, seconds: 3600},
		"usually each minute":    {world: newWorld(open(1)), seconds: 600, least: 9, most: 11},
		"often while checks run": {world: newWorld(running), seconds: 600, least: 38, most: 41},
		"never once merged":      {world: newWorld(merged), seconds: 3600, least: 1, most: 1},
		"rarely when the host wants that": {world: func() *world {
			w := newWorld(open(1))
			w.slow = true
			return w
		}(), seconds: 3600, least: 12, most: 13},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				bus := events.NewBus()
				if !test.nobody {
					defer bus.Subscribe().Close()
				}
				test.world.start(t, bus)
				time.Sleep(time.Duration(test.seconds) * time.Second)
				synctest.Wait()
				asked := test.world.count("list")
				assert.GreaterOrEqual(t, asked, test.least)
				assert.LessOrEqual(t, asked, test.most)
			})
		})
	}
}

func TestOneIsReadInFullOnlyWhenItChanged(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		bus := events.NewBus()
		defer bus.Subscribe().Close()
		w := newWorld(open(1))
		w.start(t, bus)
		time.Sleep(10 * time.Minute)
		synctest.Wait()
		assert.Equal(t, 1, w.count("read"))
		w.change(func() { w.reviews[0].Version = "2" })
		time.Sleep(2 * time.Minute)
		synctest.Wait()
		assert.Equal(t, 2, w.count("read"))
	})
}

func TestCreate(t *testing.T) {
	expected := branch.Expected{Head: "c1", Origin: "c1"}
	text := Text{Title: " First ", Body: "Why"}
	t.Run("opens one", func(t *testing.T) {
		w := newWorld()
		s := w.start(t, events.NewBus())
		before := get(t, s)
		assert.Nil(t, before.Review)
		assert.Equal(t, Text{Title: "First", Body: "## Why\n\nIt was slow.\n\n## What\n\n- First\n- Second"}, before.Draft)
		state, err := s.Create(t.Context(), "s1", text, true, expected)
		require.NoError(t, err)
		assert.Equal(t, 7, state.Review.Number)
		assert.True(t, state.Checks.Waiting)
		assert.Equal(t, []NewReview{{Title: "First", Body: "Why", Branch: "one", Base: "main", Draft: true}}, w.created)
		assert.Equal(t, 7, w.stored.Number)
		assert.Empty(t, state.Busy)
	})
	t.Run("shows the one that is there already", func(t *testing.T) {
		w := newWorld()
		s := w.start(t, events.NewBus())
		get(t, s)
		w.reviews, w.fail["create"] = []Review{open(5)}, &RefusedError{Message: "It exists."}
		state, err := s.Create(t.Context(), "s1", text, false, expected)
		require.NoError(t, err)
		assert.Equal(t, 5, state.Review.Number)
	})
	t.Run("says why the host refused", func(t *testing.T) {
		w := newWorld()
		w.fail["create"] = &RefusedError{Message: "No."}
		_, err := w.start(t, events.NewBus()).Create(t.Context(), "s1", text, false, expected)
		var refused *RefusedError
		require.ErrorAs(t, err, &refused)
	})
	for name, change := range map[string]func(*branch.State){
		"not pushed":         func(s *branch.State) { s.Origin = "c0" },
		"not committed":      func(s *branch.State) { s.Files = []branch.FileChange{{Path: "a"}} },
		"no commits":         func(s *branch.State) { s.Commits = nil },
		"base not on origin": func(s *branch.State) { s.BaseOnOrigin = false },
		"theirs":             func(s *branch.State) { s.Theirs = s.Commits },
	} {
		t.Run("refuses: "+name, func(t *testing.T) {
			w := newWorld()
			change(&w.state)
			_, err := w.start(t, events.NewBus()).Create(t.Context(), "s1", text, false, branch.Expected{Head: w.state.Head, Origin: w.state.Origin})
			var impossible *branch.ImpossibleError
			require.ErrorAs(t, err, &impossible)
			assert.Empty(t, w.created)
		})
	}
	t.Run("refuses another commit than on the screen", func(t *testing.T) {
		_, err := newWorld().start(t, events.NewBus()).Create(t.Context(), "s1", text, false, branch.Expected{Head: "c0", Origin: "c0"})
		require.ErrorIs(t, err, branch.ErrBranchChanged)
	})
}

func TestFeedbackIsSentOnce(t *testing.T) {
	review := open(1)
	review.Remarks = []Remark{{ID: "r1", Kind: RemarkOnCode, Author: "priya", File: "a.ts", Line: 4, Text: "Why?"}}
	review.Checks = []Check{{ID: "k1", Name: "test", Status: CheckFailed, Text: "Broken", LogID: "9", URL: "https://host/9"}}
	w := newWorld(review)
	s := w.start(t, events.NewBus())
	get(t, s)
	assert.Equal(t, &Summary{Reference: "#1", Status: StatusOpen, Comments: 1, Failed: 1}, s.Summary("s1"))

	_, err := s.SendFeedback(t.Context(), "s1", "m1", []string{"gone"})
	require.ErrorIs(t, err, ErrReviewChanged)
	state, err := s.SendFeedback(t.Context(), "s1", "m1", []string{"r1", "k1"})
	require.NoError(t, err)
	assert.Equal(t, []agent.Message{{ID: "m1", Text: "Address this feedback on review #1", Feedback: []agent.Feedback{
		{Kind: "comment", From: "priya", File: "a.ts", Line: 4, Text: "Why?"},
		{Kind: "check", From: "test", Text: "Broken", Output: "the log"},
	}}}, w.sent)
	assert.True(t, state.Feedback[0].Sent)
	assert.Equal(t, &Summary{Reference: "#1", Status: StatusOpen}, s.Summary("s1"))
	_, err = s.SendFeedback(t.Context(), "s1", "m2", []string{"r1"})
	require.ErrorIs(t, err, ErrReviewChanged)

	s.Withdrawn(t.Context(), "s1", "m1")
	assert.Equal(t, 1, s.Summary("s1").Comments, "it is new again")

	w.fail["log"] = &UnavailableError{}
	_, err = s.SendFeedback(t.Context(), "s1", "m3", []string{"k1"})
	require.NoError(t, err)
	assert.Equal(t, "Broken\nhttps://host/9", w.sent[1].Feedback[0].Text, "without a log, the link")

	w.fail["send"] = assert.AnError
	_, err = s.SendFeedback(t.Context(), "s1", "m4", []string{"r1"})
	require.ErrorIs(t, err, assert.AnError)
	assert.Equal(t, 1, s.Summary("s1").Comments, "what was not sent stays new")
}

func TestTheCodeReviewFollowsTheSourceBranchWithAPush(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		review := open(1)
		review.Base = "release"
		w := newWorld(review)
		s := w.start(t, events.NewBus())
		get(t, s)
		s.Pushed("s1")
		synctest.Wait()
		assert.Empty(t, w.retargets, "somebody has chosen that on the host")

		w.change(func() { w.stored.Retarget, w.fail["retarget"] = true, &RefusedError{Message: "No."} })
		assert.Equal(t, "main", get(t, s).Retargets)
		s.Pushed("s1")
		synctest.Wait()
		assert.Equal(t, "Review #1 still goes into release: No.", get(t, s).Problem)
		w.change(func() { delete(w.fail, "retarget") })
		state, err := s.Retarget(t.Context(), "s1")
		require.NoError(t, err)
		assert.Empty(t, state.Problem)
		assert.Equal(t, "main", state.Review.Base)
		assert.False(t, w.stored.Retarget)
	})
}

func TestWhatIsOverIsKnownAfterAStart(t *testing.T) {
	w := newWorld()
	w.stored.Number, w.stored.Status = 4, StatusMerged
	assert.Equal(t, &Summary{Reference: "#1", Status: StatusMerged}, w.start(t, events.NewBus()).Summary("s1"))
}

func TestAHostWithoutAnAnswerKeepsWhatIsKnown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(open(1))
		s := w.start(t, events.NewBus())
		get(t, s)
		time.Sleep(time.Minute)
		w.change(func() { w.fail["list"] = &UnavailableError{Availability: AvailabilityUnreachable, Hint: "No answer."} })
		state := get(t, s)
		assert.Equal(t, AvailabilityUnreachable, state.Availability)
		assert.Equal(t, 1, state.Review.Number)
		assert.Equal(t, time.Minute, time.Since(state.CheckedAt))
	})
}

// slowLog answers once it has been asked twice, or after a while.
type slowLog struct {
	*world
	asked chan struct{}
}

func (s slowLog) Log(context.Context, Project, string) (string, error) {
	select {
	case s.asked <- struct{}{}:
	case <-s.asked:
	case <-time.After(300 * time.Millisecond):
	}
	return "log", nil
}

// Two presses are two messages with IDs of their own.
func TestFeedbackThatIsAskedForTwiceAtOnce(t *testing.T) {
	r := open(1)
	r.Checks = []Check{{ID: "c", Name: "ci", Status: CheckFailed, LogID: "9"}}
	w := newWorld(r)
	s := NewService(Options{
		Host: slowLog{w, make(chan struct{})}, Repository: storedRows{w}, Sessions: sessionRows{w}, Branches: branchStates{w}, Chats: w,
		Bus: events.NewBus(), Logger: slog.New(slog.DiscardHandler),
	})
	defer s.Close()
	get(t, s)
	errs := make(chan error, 2)
	for _, id := range []agent.MessageID{"m1", "m2"} {
		go func() {
			_, err := s.SendFeedback(t.Context(), "s1", id, []string{"c"})
			errs <- err
		}()
	}
	first, second := <-errs, <-errs
	assert.Len(t, w.sent, 1)
	assert.NotEqual(t, first == nil, second == nil, "%v, %v", first, second)
}

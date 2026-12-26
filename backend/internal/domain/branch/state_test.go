package branch

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/internal/domain/worktree"
)

const me = "me@example.com"

var one = worktree.Worktree{SessionID: "s1", Branch: "HAR-142", BaseBranch: "main"}

func commitBy(email, sha, parent, subject string) Commit {
	return Commit{SHA: sha, Parents: []string{parent}, AuthorName: email, AuthorEmail: email, Message: Message{Subject: subject}}
}

// at is a branch with two commits of ours, and with changes. Origin has pushed of them.
func at(pushed int, change func(*Snapshot)) Snapshot {
	s := Snapshot{
		Head: "c2", CheckedOut: "HAR-142", BaseExists: true, HasOrigin: true, UserEmail: me,
		Files:         []FileChange{{Path: "src/retry.ts", Added: 3, Removed: 1}},
		Commits:       []Commit{commitBy(me, "c2", "c1", "HAR-142: Second"), commitBy(me, "c1", "c0", "HAR-142: First")},
		AheadOfOrigin: []string{"c2", "c1"}[:2-pushed],
	}
	s.Origin = []string{"", "c1", "c2"}[pushed]
	if change != nil {
		change(&s)
	}
	return s
}

func TestWhatIsPossible(t *testing.T) {
	clean := func(s *Snapshot) { s.Files = nil }
	theirs := func(s *Snapshot) {
		s.Origin, s.OnlyOnOrigin, s.NeverOurs = "t1", []Commit{commitBy("priya@example.com", "t1", "c2", "Theirs")}, []string{"t1"}
	}
	squashed := func(s *Snapshot) {
		s.Files, s.Origin, s.OnlyOnOrigin = nil, "o1", []Commit{commitBy(me, "o1", "c0", "Before")}
	}
	const no = ""
	for name, test := range map[string]struct {
		snapshot Snapshot
		steps    Steps
		refused  string // A part of the reason, or no.
	}{
		"commit":                       {at(0, nil), Steps{Shape: ShapeCommit}, no},
		"commit nothing":               {at(0, clean), Steps{Shape: ShapeCommit}, "no changes"},
		"fold":                         {at(0, nil), Steps{Shape: ShapeFold}, no},
		"fold nothing":                 {at(0, clean), Steps{Shape: ShapeFold}, "nothing to put"},
		"squash":                       {at(0, clean), Steps{Shape: ShapeSquash}, no},
		"squash one":                   {at(0, func(s *Snapshot) { s.Files, s.Commits = nil, s.Commits[1:] }), Steps{Shape: ShapeSquash}, "nothing to put"},
		"squash without commits":       {at(0, func(s *Snapshot) { s.Commits = nil }), Steps{Shape: ShapeSquash}, "no commit to change"},
		"reword":                       {at(0, clean), Steps{Shape: ShapeReword}, no},
		"nothing":                      {at(0, nil), Steps{}, "nothing to do"},
		"push":                         {at(0, nil), Steps{Push: PushNormal}, no},
		"push nothing":                 {at(2, nil), Steps{Push: PushNormal}, "has everything"},
		"commit and push":              {at(2, nil), Steps{Shape: ShapeCommit, Push: PushNormal}, no},
		"no origin":                    {at(0, func(s *Snapshot) { s.HasOrigin = false }), Steps{Push: PushNormal}, "no remote"},
		"squash of what is pushed":     {at(1, nil), Steps{Shape: ShapeSquash, Push: PushNormal}, "only a force push"},
		"the same with force":          {at(1, nil), Steps{Shape: ShapeSquash, Push: PushForce}, no},
		"fold into what is not pushed": {at(1, nil), Steps{Shape: ShapeFold, Push: PushNormal}, no},
		"fold into what is pushed":     {at(2, nil), Steps{Shape: ShapeFold, Push: PushNormal}, "only a force push"},
		"push after a squash":          {at(0, squashed), Steps{Push: PushNormal}, "only a force push"},
		"force after a squash":         {at(0, squashed), Steps{Push: PushForce}, no},
		"they have pushed":             {at(2, theirs), Steps{Shape: ShapeCommit, Push: PushForce}, "Somebody else"},
		"commit though they have":      {at(2, theirs), Steps{Shape: ShapeCommit}, no},
		"rewrite though they have":     {at(2, theirs), Steps{Shape: ShapeFold}, "Bring that in first"},
		"push without commits":         {at(1, func(s *Snapshot) { s.Head, s.Commits, s.AheadOfOrigin, s.OnlyOnOrigin = "c0", nil, nil, s.Commits[1:] }), Steps{Push: PushForce}, "no commits of its own"},
		"somebody else's below":        {at(0, func(s *Snapshot) { s.Commits[1].AuthorEmail = "priya@example.com" }), Steps{Shape: ShapeSquash}, "somebody else"},
		"reword above theirs":          {at(0, func(s *Snapshot) { s.Commits[1].AuthorEmail = "priya@example.com" }), Steps{Shape: ShapeReword}, no},
		"a merge":                      {at(0, func(s *Snapshot) { s.Commits[0].Parents = []string{"c1", "m"} }), Steps{Shape: ShapeFold}, "merge"},
		"nobody is known":              {at(0, func(s *Snapshot) { s.UserEmail = "" }), Steps{Shape: ShapeFold}, "somebody else"},
		"another branch":               {at(0, func(s *Snapshot) { s.CheckedOut = "x" }), Steps{Shape: ShapeCommit}, "is on x, and not on HAR-142"},
		"no branch":                    {at(0, func(s *Snapshot) { s.CheckedOut = "" }), Steps{Push: PushNormal}, "on no branch"},
		"a rebase":                     {at(0, func(s *Snapshot) { s.Operation = true }), Steps{Shape: ShapeCommit}, "under way"},
	} {
		t.Run(name, func(t *testing.T) {
			test.steps.Message = Message{Subject: "x"}
			test.steps.Expected = Expected{Head: test.snapshot.Head, Origin: test.snapshot.Origin}
			state := describe(one, test.snapshot, Stored{})
			err := state.check(test.steps)
			if test.refused == no {
				require.NoError(t, err)
			} else {
				require.ErrorAs(t, err, new(*ImpossibleError))
				assert.ErrorContains(t, err, test.refused)
			}
			if test.steps.Shape != ShapeNone && test.steps.Shape != ShapeFold {
				test.steps.Message.Subject = " "
				require.Error(t, state.check(test.steps), "without a message")
			}
			for _, other := range []Expected{{Head: "other", Origin: test.snapshot.Origin}, {Head: test.snapshot.Head, Origin: "other"}} {
				test.steps.Expected = other
				if state.Blocked == "" {
					require.ErrorIs(t, state.check(test.steps), ErrBranchChanged)
				}
			}
		})
	}
}

func TestTheirsAndUndo(t *testing.T) {
	stored := Stored{Undo: Undo{What: "squash", Before: "b", After: "c2", Origin: "c1"}}
	state := describe(one, at(1, func(s *Snapshot) {
		s.OnlyOnOrigin = []Commit{commitBy(me, "x2", "x1", "From my other computer"), commitBy(me, "x1", "c0", "Before")}
		s.NeverOurs = []string{"x2"}
	}), stored)
	assert.Equal(t, "x2", state.Theirs[0].SHA, "this branch never had it, whoever wrote it")
	assert.Equal(t, "x1", state.Replaced[0].SHA)
	assert.Nil(t, state.Undoable)

	assert.Equal(t, &Undoable{What: "squash", Commit: "c2"}, describe(one, at(1, nil), stored).Undoable)
	assert.Nil(t, describe(one, at(2, nil), stored).Undoable, "it is pushed")
	stored.Undo.After = "c1"
	assert.Nil(t, describe(one, at(1, nil), stored).Undoable, "something came after it")
	assert.Equal(t, worktree.Summary{Files: 1, Added: 3, Removed: 1, ToPush: 1, Replaced: 1, Problem: true}, state.summarize())
}

func TestDrafts(t *testing.T) {
	files := []FileChange{{Path: "src/retry.ts"}}
	first, second, third := Commit{Message: Message{"HAR-1: First", "Why"}}, Commit{Message: Message{"HAR-1: Second", ""}}, Commit{Message: Message{"Third", ""}}
	assert.Equal(t, Message{"HAR-1: Update retry.ts", ""}, draftCommit("har-1", files))
	assert.Equal(t, Message{"Update 2 files", ""}, draftCommit("retries", append(files, files...)))
	assert.Zero(t, draftCommit("har-1", nil))
	assert.Equal(t, Message{"HAR-1: Update retry.ts", ""}, draftSquash("har-1", nil, files))
	assert.Equal(t, Message{"HAR-1: First", "Why"}, draftSquash("har-1", []Commit{first}, files))
	assert.Equal(t, Message{"HAR-1: First", "Why"}, draftSquash("har-1", []Commit{first}, nil))
	assert.Equal(t, Message{"HAR-1: First", "Why\n\nSecond"}, draftSquash("har-1", []Commit{second, first}, nil))
	assert.Equal(t, Message{"HAR-1: First", "Why\n\n- Second\n- Third"}, draftSquash("har-1", []Commit{third, second, first}, files))
	assert.Equal(t, "A\n\nb\n", Message{" A ", "\nb\n"}.Text())
}

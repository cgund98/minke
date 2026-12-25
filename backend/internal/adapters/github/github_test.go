package github

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/internal/domain/codereview"
)

var project = codereview.Project{Server: "github.com", Owner: "acme", Name: "app"}

// scripted returns a Host whose gh is a shell script.
func scripted(t *testing.T, script string) Host {
	t.Helper()
	path := filepath.Join(t.TempDir(), "gh")
	require.NoError(t, os.WriteFile(path, []byte("#!/bin/sh\n"+script), 0o700)) //nolint:gosec // It has to run.
	return New(path)
}

// answers is a gh that prints a file and exits with code.
func answers(t *testing.T, content, code string) Host {
	t.Helper()
	file := filepath.Join(t.TempDir(), "answer")
	require.NoError(t, os.WriteFile(file, []byte(content), 0o600))
	return scripted(t, "cat '"+file+"'\necho 'gh: it failed' >&2\nexit "+code+"\n")
}

func TestReadWhatGitHubReallySaid(t *testing.T) {
	content, err := os.ReadFile("testdata/read.json")
	require.NoError(t, err)
	review, err := answers(t, string(content), "0").Read(t.Context(), project, 15293)
	require.NoError(t, err)
	assert.Equal(t, "#15293", review.Reference)
	assert.Equal(t, codereview.StatusOpen, review.Status)
	assert.Equal(t, codereview.DecisionChangesRequested, review.Decision)
	require.Len(t, review.Checks, 3)
	failed := review.Checks[0]
	assert.Equal(t, codereview.CheckFailed, failed.Status)
	assert.Equal(t, `The step "Run attestation command set integration tests" failed.`, failed.Text, "exit code 1 says nothing")
	assert.Empty(t, failed.File)
	assert.Equal(t, "149287491794", failed.LogID)
	assert.NotEmpty(t, review.Remarks)
	for _, remark := range review.Remarks {
		assert.False(t, remark.At.IsZero())
	}
}

func TestTranslation(t *testing.T) {
	p := pullRequest{State: "OPEN", Mergeable: "CONFLICTING"}
	p.ReviewThreads.Nodes = []thread{{IsOutdated: true, Path: "a.go", Line: 3, Comments: lastComments{TotalCount: 3, Nodes: []written{
		{ID: "1", AuthorAssociation: "NONE", Author: &author{Login: "stranger"}},
		{ID: "2", AuthorAssociation: "NONE", Author: &author{Login: "me"}},
		{ID: "3", AuthorAssociation: "MEMBER"},
	}}}}
	p.Reviews.Nodes = []written{{ID: "4", State: "PENDING"}}
	review := p.toReview("me")
	assert.Equal(t, codereview.NeedsRebaseConflicts, review.NeedsRebase)
	require.Len(t, review.Remarks, 3, "a review that was not sent off is nobody's business")
	assert.True(t, review.Remarks[0].Outside)
	assert.Zero(t, review.Remarks[0].Line, "the code has changed since")
	assert.False(t, review.Remarks[0].Reply)
	assert.True(t, review.Remarks[1].Own)
	assert.False(t, review.Remarks[1].Outside)
	assert.True(t, review.Remarks[1].Reply)
	assert.Equal(t, "ghost", review.Remarks[2].Author)

	c := check{Status: "COMPLETED", Conclusion: "FAILURE"}
	c.Annotations.Nodes = append(c.Annotations.Nodes, struct {
		Path, AnnotationLevel, Message string
		Location                       struct{ Start struct{ Line int } }
	}{Path: "a.go", AnnotationLevel: "FAILURE", Message: "Undefined"})
	assert.Equal(t, "Undefined", c.toCheck().Text)
	assert.Equal(t, codereview.CheckRunning, check{Status: "IN_PROGRESS"}.toCheck().Status)
	assert.Equal(t, codereview.CheckFailed, check{TypeName: "StatusContext", State: "ERROR"}.toCheck().Status)
	assert.Equal(t, codereview.CheckPassed, check{Status: "COMPLETED", Conclusion: "SKIPPED"}.toCheck().Status)
}

func TestList(t *testing.T) {
	const found = `{"data":{"rateLimit":{"remaining":400},"repository":{"isFork":false,
		"b0":{"nodes":[{"number":3,"state":"OPEN"},{"number":4,"state":"OPEN","isCrossRepository":true}]},"n0":null}},
		"errors":[{"type":"NOT_FOUND","path":["repository","n0"],"message":"Could not resolve"}]}`
	reviews, slow, err := answers(t, found, "1").List(t.Context(), project, []codereview.Wanted{{Branch: "one", Number: 2}})
	require.NoError(t, err, "a number that is gone does not hide the rest")
	require.Len(t, reviews[0], 1, "a fork may use the same name")
	assert.Equal(t, 3, reviews[0][0].Number)
	assert.True(t, slow)

	_, _, err = answers(t, `{"data":{"repository":{"isFork":true}}}`, "0").List(t.Context(), project, []codereview.Wanted{{Branch: "one"}})
	assert.Equal(t, codereview.AvailabilityFork, availabilityOf(t, err))
}

func availabilityOf(t *testing.T, err error) codereview.Availability {
	t.Helper()
	var unavailable *codereview.UnavailableError
	require.ErrorAs(t, err, &unavailable)
	return unavailable.Availability
}

func TestWhyThereIsNoAnswer(t *testing.T) {
	read := func(h Host) error {
		_, err := h.Read(t.Context(), project, 1)
		return err
	}
	assert.Equal(t, codereview.AvailabilitySignedOut, availabilityOf(t, read(answers(t, "", "4"))))
	assert.Equal(t, codereview.AvailabilitySignedOut, availabilityOf(t, read(answers(t, `{"message":"Bad credentials","status":"401"}`, "1"))))
	assert.Equal(t, codereview.AvailabilityUnreachable, availabilityOf(t, read(answers(t, "", "1"))))
	assert.Equal(t, codereview.AvailabilityUnreachable, availabilityOf(t, read(answers(t, `{"message":"Oops","status":"502"}`, "1"))))
	assert.Equal(t, codereview.AvailabilityNotInstalled, availabilityOf(t, read(New("/nowhere/gh"))))

	_, err := answers(t, `{"message":"Validation Failed","errors":[{"message":"A pull request already exists for acme:one."}],"status":"422"}`, "1").
		Create(t.Context(), project, codereview.NewReview{})
	var refused *codereview.RefusedError
	require.ErrorAs(t, err, &refused)
	assert.Equal(t, "A pull request already exists for acme:one.", refused.Message)
}

func TestWhatPeopleWriteIsNoArgument(t *testing.T) {
	seen := t.TempDir()
	h := scripted(t, "echo \"$@\" > '"+seen+"/args'; cat > '"+seen+"/input'; echo '{\"number\":12}'")
	number, err := h.Create(t.Context(), project, codereview.NewReview{Title: "--hostname evil", Body: "$(rm)", Branch: "one", Base: "main", Draft: true})
	require.NoError(t, err)
	assert.Equal(t, 12, number)
	args, err := os.ReadFile(filepath.Join(seen, "args")) //nolint:gosec // Of this test.
	require.NoError(t, err)
	assert.Equal(t, "api --hostname github.com --method POST repos/acme/app/pulls --input -\n", string(args))
	input, err := os.ReadFile(filepath.Join(seen, "input")) //nolint:gosec // Of this test.
	require.NoError(t, err)
	assert.JSONEq(t, `{"title":"--hostname evil","body":"$(rm)","head":"one","base":"main","draft":true}`, string(input))
}

func TestLog(t *testing.T) {
	h := scripted(t, `case "$*" in *--allow-escape-sequences*) echo "unknown flag: --allow-escape-sequences" >&2; exit 1;; esac
printf '2026-01-01T10:00:00.123Z \033[31mFAIL\033[0m a\r\n2026-01-01T10:00:01.1Z done\n'`)
	log, err := h.Log(t.Context(), project, "9")
	require.NoError(t, err, "an older gh does not know the flag")
	assert.Equal(t, "FAIL a\ndone", log)

	long := endOfLog(strings.Repeat("a line of a log\n", 1000))
	assert.Equal(t, maxLogLines, strings.Count(long, "\n")+1)
	assert.LessOrEqual(t, len(endOfLog(strings.Repeat("é", maxLogBytes))), maxLogBytes)
}

func TestAddresses(t *testing.T) {
	for address, want := range map[string]codereview.Project{
		"https://github.com/acme/app.git":          project,
		"https://user:secret@GitHub.com/acme/app/": project,
		"git@github.com:acme/app.git":              project,
		"ssh://git@github.com:22/acme/app.git":     project,
		"work:acme/app":                            {Server: "work", Owner: "acme", Name: "app"},
		"/somewhere/app.git":                       {},
		"../app":                                   {},
		"https://gitlab.com/group/sub/app":         {},
		"-oProxyCommand=x:acme/app":                {},
	} {
		got, _, ok := parseAddress(address)
		assert.Equal(t, want, got, address)
		assert.Equal(t, want != codereview.Project{}, ok, address)
	}
}

func TestFindAndTemplate(t *testing.T) {
	folder := t.TempDir()
	git := func(args ...string) {
		out, err := exec.Command("git", append([]string{"-C", folder}, args...)...).CombinedOutput() //nolint:gosec // Of this test.
		require.NoError(t, err, string(out))
	}
	git("init", "-q")
	h := scripted(t, "exit 1")
	_, err := h.Find(t.Context(), folder)
	assert.Equal(t, codereview.AvailabilityUnknownHost, availabilityOf(t, err))
	git("remote", "add", "origin", "https://git.example.com/acme/app")
	_, err = h.Find(t.Context(), folder)
	assert.Equal(t, codereview.AvailabilityUnknownHost, availabilityOf(t, err), "gh is not signed in there")
	git("remote", "set-url", "origin", "gh:acme/app")
	git("config", "url.git@github.com:.insteadOf", "gh:")
	found, err := scripted(t, "exit 1").Find(t.Context(), folder)
	require.NoError(t, err)
	assert.Equal(t, project, found)

	text, err := h.Template(folder)
	require.NoError(t, err)
	assert.Empty(t, text)
	require.NoError(t, os.MkdirAll(filepath.Join(folder, ".github"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(folder, ".github", "PULL_REQUEST_TEMPLATE.md"), []byte("## Why\n"), 0o600))
	text, err = h.Template(folder)
	require.NoError(t, err)
	assert.Equal(t, "## Why", text)
}

func TestTemplateIsFoundInOrder(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	for _, place := range []string{"docs", ".", ".github"} {
		require.NoError(t, os.MkdirAll(filepath.Join(folder, place), 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(folder, place, "Pull_Request_Template.md"), []byte(place), 0o600))
		text, err := Host{}.Template(folder)
		require.NoError(t, err)
		assert.Equal(t, place, text)
	}

	require.NoError(t, os.RemoveAll(filepath.Join(folder, ".github")))
	require.NoError(t, os.WriteFile(filepath.Join(folder, ".github"), nil, 0o600))
	text, err := Host{}.Template(folder)
	require.NoError(t, err)
	assert.Equal(t, ".", text, "a file has no template in it")
}

// An agent can write to the folder, and what is read goes into its sandbox.
func TestTemplateStaysInTheFolder(t *testing.T) {
	t.Parallel()
	const name = "pull_request_template.md"
	outside := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(outside, name), []byte("secret"), 0o600))
	for what, prepare := range map[string]func(folder string) error{
		"a linked folder": func(folder string) error { return os.Symlink(outside, filepath.Join(folder, ".github")) },
		"a linked file": func(folder string) error {
			return os.Symlink(filepath.Join(outside, name), filepath.Join(folder, name))
		},
		"a named pipe": func(folder string) error { return syscall.Mkfifo(filepath.Join(folder, name), 0o600) },
		"a folder":     func(folder string) error { return os.Mkdir(filepath.Join(folder, name), 0o700) },
		"a long file": func(folder string) error {
			return os.WriteFile(filepath.Join(folder, name), make([]byte, maxTemplate+1), 0o600)
		},
	} {
		folder := t.TempDir()
		require.NoError(t, prepare(folder), what)
		text, err := Host{}.Template(folder)
		require.Error(t, err, what)
		assert.Empty(t, text, what)

		require.NoError(t, os.Mkdir(filepath.Join(folder, "docs"), 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(folder, "docs", name), []byte("## Why"), 0o600))
		text, err = Host{}.Template(folder)
		require.NoError(t, err, what)
		assert.Equal(t, "## Why", text, "the next place counts after "+what)
	}

	folder := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(folder, "template.md"), []byte("## Why"), 0o600))
	require.NoError(t, os.Symlink("template.md", filepath.Join(folder, name)))
	text, err := Host{}.Template(folder)
	require.NoError(t, err)
	assert.Equal(t, "## Why", text, "a link may stay inside")
}

func TestOnlyTheNewestRunOfACheckCounts(t *testing.T) {
	run := func(id, name, workflow, conclusion string, minute int) check {
		c := check{TypeName: "CheckRun", ID: id, Name: name, Status: "COMPLETED", Conclusion: conclusion, StartedAt: time.Date(2026, 1, 1, 0, minute, 0, 0, time.UTC)}
		c.CheckSuite.WorkflowRun = &workflowRun{Event: "push"}
		c.CheckSuite.WorkflowRun.Workflow.Name = workflow
		return c
	}
	l := checkList{Nodes: []check{
		run("1", "test", "CI", "SUCCESS", 5), run("2", "test", "CI", "TIMED_OUT", 1), run("3", "test", "Nightly", "FAILURE", 1),
		{TypeName: "StatusContext", ID: "4", Context: "test", State: "SUCCESS"},
	}}
	ids := func(checks []codereview.Check) (all []string) {
		for _, c := range checks {
			all = append(all, c.ID+" "+string(c.Status))
		}
		return all
	}
	passed, failed := " "+string(codereview.CheckPassed), " "+string(codereview.CheckFailed)
	assert.Equal(t, []string{"1" + passed, "3" + failed, "4" + passed}, ids(l.toChecks("FAILURE", pullRequest{})))

	l.PageInfo.HasNextPage = true
	assert.Len(t, l.toChecks("FAILURE", pullRequest{}), 3, "one that failed is there already")
	l.Nodes = l.Nodes[:1]
	assert.Equal(t, []string{"1" + passed, "more-c1" + failed}, ids(l.toChecks("FAILURE", pullRequest{HeadRefOid: "c1"})))
	assert.Len(t, l.toChecks("SUCCESS", pullRequest{}), 1)
}

func TestLastCommentsOfALongThread(t *testing.T) {
	p := pullRequest{State: "OPEN"}
	p.ReviewThreads.Nodes = []thread{{Comments: lastComments{TotalCount: 60, Nodes: []written{{ID: "11"}, {ID: "12"}}}}}
	review := p.toReview("me")
	assert.True(t, review.Remarks[0].Reply, "the first one was not read")
}

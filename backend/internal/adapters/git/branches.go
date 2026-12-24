package git

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/cgund98/minke/backend/internal/domain/branch"
	"github.com/cgund98/minke/backend/internal/domain/worktree"
)

const originRefs = "refs/remotes/origin/"

// Branches is the branch.Git for this computer.
type Branches struct{}

var _ branch.Git = Branches{}

// Read asks Git for everything about a branch. It changes no ref, no file, and not the
// index.
func (Branches) Read(ctx context.Context, w worktree.Worktree, stored branch.Stored) (s branch.Snapshot, err error) {
	ctx, cancel := context.WithTimeout(ctx, statusTimeout)
	defer cancel()
	s.Operation = operationIn(w)
	if s.Head, err = commitOf(ctx, w.Folder, "HEAD"); err != nil {
		return s, err
	}
	if s.Head == "" {
		return s, &worktree.RefusedError{Reason: "The worktree has no commit."}
	}
	head, err := optional(run(ctx, w.Folder, "symbolic-ref", "--quiet", "HEAD"))
	if err != nil {
		return s, err
	}
	s.CheckedOut = strings.TrimPrefix(head, headRefs)
	ident, err := optional(run(ctx, w.Folder, "var", "GIT_AUTHOR_IDENT"))
	if err != nil {
		return s, err
	}
	if _, email, ok := strings.Cut(ident, "<"); ok {
		s.UserEmail, _, _ = strings.Cut(email, ">")
	}
	origin, err := optional(run(ctx, w.Folder, "config", "--get", "remote.origin.url"))
	if err != nil {
		return s, err
	}
	s.HasOrigin = origin != ""

	bases, exists, err := basesOf(ctx, w)
	if err != nil {
		return s, err
	}
	s.BaseExists = exists
	if s.Commits, err = listCommits(ctx, w, "HEAD", bases); err != nil {
		return s, err
	}
	if s.Origin, err = commitOf(ctx, w.Folder, originRefs+w.Branch); err != nil {
		return s, err
	}
	if err := compareWithOrigin(ctx, w, stored.BroughtIn, &s); err != nil {
		return s, err
	}
	index, err := stageInCopy(ctx, w)
	if err != nil {
		return s, err
	}
	defer index.remove()
	out, err := index.call(w, "diff", "--cached", "--numstat", "-z", "--no-renames", "--no-ext-diff", "--no-textconv", "HEAD").run(ctx)
	if err != nil {
		return s, refused(err)
	}
	for entry := range strings.SplitSeq(out, "\x00") {
		if file, ok := parseCounts(entry); ok {
			s.Files = append(s.Files, file)
		}
	}
	return s, nil
}

// optional turns what Git has no answer for into an empty answer.
func optional(out string, err error) (string, error) {
	if isRefusal(err) {
		return "", nil
	}
	return strings.TrimSpace(out), err
}

// operationIn looks for what Git itself looks for.
func operationIn(w worktree.Worktree) bool {
	return slices.ContainsFunc([]string{"MERGE_HEAD", "CHERRY_PICK_HEAD", "REVERT_HEAD", "sequencer", "rebase-merge", "rebase-apply"},
		func(name string) bool { return exists(filepath.Join(w.Registration, name)) })
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// basesOf returns the commits whose history does not belong to the branch.
func basesOf(ctx context.Context, w worktree.Worktree) (commits []string, exists bool, err error) {
	base, err := commitOf(ctx, w.Folder, headRefs+w.BaseBranch)
	if err != nil {
		return nil, false, err
	}
	if base == "" {
		return []string{w.BaseCommit}, false, nil
	}
	return []string{base, w.BaseCommit}, true, nil
}

// listCommits returns what tip reaches and none of without does, the newest first.
func listCommits(ctx context.Context, w worktree.Worktree, tip string, without []string) ([]branch.Commit, error) {
	log := func(args ...string) (string, error) {
		args = append([]string{"log", "-z", "--topo-order", "--no-show-signature", "--encoding=UTF-8", "--no-ext-diff", "--no-textconv"}, args...)
		args = append(append(args, tip, "--not"), without...)
		out, err := run(ctx, w.Folder, append(args, "--")...)
		return strings.TrimSuffix(out, "\x00"), refused(err)
	}
	const fields = 6
	out, err := log("--format=%H%x00%P%x00%an%x00%ae%x00%s%x00%b")
	if err != nil || out == "" {
		return nil, err
	}
	parts := strings.Split(out, "\x00")
	// The last body may be empty, and its end was then taken for the end of the list.
	for len(parts)%fields != 0 {
		parts = append(parts, "")
	}
	var commits []branch.Commit
	places := map[string]int{}
	for part := range slices.Chunk(parts, fields) {
		places[part[0]] = len(commits)
		commits = append(commits, branch.Commit{
			SHA: part[0], Parents: strings.Fields(part[1]), AuthorName: part[2], AuthorEmail: part[3],
			Message: branch.Message{Subject: part[4], Body: strings.TrimSpace(part[5])},
		})
	}
	out, err = log("--numstat", "--no-renames", "--format=%H")
	if err != nil {
		return nil, err
	}
	place := 0
	for entry := range strings.SplitSeq(out, "\x00") {
		entry = strings.TrimPrefix(entry, "\n")
		if file, ok := parseCounts(entry); ok {
			commits[place].Files = append(commits[place].Files, file)
		} else if at, ok := places[entry]; ok {
			place = at
		}
	}
	return commits, nil
}

// parseCounts reads a line of --numstat: added, removed, and the path, between tabs.
func parseCounts(entry string) (branch.FileChange, bool) {
	parts := strings.SplitN(entry, "\t", 3)
	if len(parts) < 3 {
		return branch.FileChange{}, false
	}
	file := branch.FileChange{Path: parts[2], Binary: parts[0] == "-"}
	file.Added, _ = strconv.Atoi(parts[0]) // It is "-" for a binary file.
	file.Removed, _ = strconv.Atoi(parts[1])
	return file, true
}

func compareWithOrigin(ctx context.Context, w worktree.Worktree, broughtIn string, s *branch.Snapshot) error {
	if s.Origin == "" {
		for _, commit := range s.Commits {
			s.AheadOfOrigin = append(s.AheadOfOrigin, commit.SHA)
		}
		return nil
	}
	ahead, err := listHashes(ctx, w, "", "HEAD", "^"+s.Origin)
	if err != nil {
		return err
	}
	for _, commit := range s.Commits { // Without what came from the base.
		if slices.Contains(ahead, commit.SHA) {
			s.AheadOfOrigin = append(s.AheadOfOrigin, commit.SHA)
		}
	}
	if s.OnlyOnOrigin, err = listCommits(ctx, w, s.Origin, []string{"HEAD"}); err != nil || len(s.OnlyOnOrigin) == 0 {
		return err
	}
	// Everything the branch has ever been at. Without a reflog all of it counts as not
	// ours, which is the safe side.
	held, err := optional(run(ctx, w.Folder, "log", "--walk-reflogs", "--format=%H", headRefs+w.Branch, "--"))
	if err != nil {
		return err
	}
	var not strings.Builder
	for _, commit := range append(strings.Fields(held), broughtIn) {
		if commit != "" {
			not.WriteString("^" + commit + "\n")
		}
	}
	s.NeverOurs, err = listHashes(ctx, w, not.String(), "--ignore-missing", s.Origin, "^HEAD", "--stdin")
	return err
}

func listHashes(ctx context.Context, w worktree.Worktree, input string, args ...string) ([]string, error) {
	out, err := call{folder: w.Folder, args: append([]string{"rev-list"}, args...), input: input}.run(ctx)
	return strings.Fields(out), refused(err)
}

// indexCopy is an index in which everything is staged. The person's own stays as it is.
type indexCopy struct{ folder string }

func (i indexCopy) remove() { _ = os.RemoveAll(i.folder) }

func (i indexCopy) call(w worktree.Worktree, args ...string) call {
	return call{folder: w.Folder, args: args, env: []string{"GIT_INDEX_FILE=" + filepath.Join(i.folder, "index")}}
}

func stageInCopy(ctx context.Context, w worktree.Worktree) (index indexCopy, err error) {
	index.folder, err = os.MkdirTemp("", "minke-index-")
	if err != nil {
		return index, err
	}
	defer func() {
		if err != nil {
			index.remove()
		}
	}()
	if err := copyFile(filepath.Join(w.Registration, "index"), filepath.Join(index.folder, "index")); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return index, err
	}
	_, err = index.call(w, "add", "--all", "--ignore-errors").run(ctx)
	var command *commandError
	if errors.As(err, &command) && command.code == 1 {
		// Only some files cannot be added, such as a repository without a commit. The rest
		// can still be shown and pushed. A commit fails, and says which they are.
		err = nil
	}
	return index, refused(err)
}

func copyFile(from, to string) (err error) {
	source, err := os.Open(from) //nolint:gosec // Git's own file.
	if err != nil {
		return err
	}
	defer func() { _ = source.Close() }()
	target, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // In a new folder of ours.
	if err != nil {
		return err
	}
	_, err = io.Copy(target, source)
	return errors.Join(err, target.Close())
}

// step is a command that changes something. The setting means nothing to Git: CleanUp
// recognizes the process by it.
func step(ctx context.Context, w worktree.Worktree, input string, args ...string) (string, error) {
	return call{folder: w.Folder, args: append([]string{"-c", stepMark(w)}, args...), input: input}.run(ctx)
}

func stepMark(w worktree.Worktree) string { return "minke.step=" + w.Registration }

func stopped(kind branch.ProblemKind, message, output string) error {
	return &branch.StoppedError{Problem: branch.Problem{Kind: kind, Message: message, Output: end(output)}}
}

// EarlierSubjects shows how messages are written in this repository.
func (Branches) EarlierSubjects(ctx context.Context, w worktree.Worktree) ([]string, error) {
	out, err := run(ctx, w.Folder, "log", "-15", "--no-merges", "--no-show-signature", "--encoding=UTF-8", "--format=%s", w.BaseCommit, "--")
	return strings.FieldsFunc(out, func(r rune) bool { return r == '\n' }), refused(err)
}

// CommitAll commits every change.
func (Branches) CommitAll(ctx context.Context, w worktree.Worktree, message branch.Message, skipHooks bool) error {
	return stageAndCommit(ctx, w, message.Text(), skipHooks, "--file=-")
}

// FoldAll puts every change into the last commit.
func (Branches) FoldAll(ctx context.Context, w worktree.Worktree, skipHooks bool) error {
	return stageAndCommit(ctx, w, "", skipHooks, "--amend", "--no-edit")
}

func stageAndCommit(ctx context.Context, w worktree.Worktree, input string, skipHooks bool, args ...string) error {
	if _, err := step(ctx, w, "", "add", "--all"); err != nil {
		return commitProblem(err, skipHooks)
	}
	return commit(ctx, w, input, skipHooks, args...)
}

// Reword leaves out what is staged.
func (Branches) Reword(ctx context.Context, w worktree.Worktree, message branch.Message, skipHooks bool) error {
	return commit(ctx, w, message.Text(), skipHooks, "--amend", "--only", "--allow-empty", "--file=-")
}

func commit(ctx context.Context, w worktree.Worktree, input string, skipHooks bool, args ...string) error {
	// By a setting, lines that start with # could be dropped.
	args = append([]string{"commit", "--quiet", "--cleanup=whitespace"}, args...)
	if skipHooks {
		args = append(args, "--no-verify")
	}
	_, err := step(ctx, w, input, args...)
	return commitProblem(err, skipHooks)
}

// commitProblem tells a hook from Git, which itself fails with another code than 1,
// except when there is nothing to commit.
func commitProblem(err error, skipHooks bool) error {
	var command *commandError
	if !errors.As(err, &command) {
		return err
	}
	output := strings.TrimSpace(command.output + "\n" + command.stdout)
	switch {
	case strings.Contains(output, "doing so would make\nit empty"):
		return stopped(branch.ProblemCommit, "The changes take back all that the last commit does. Nothing would be left of it.", output)
	case strings.Contains(command.stdout, "nothing to commit"):
		return stopped(branch.ProblemCommit, "Git found nothing to commit.", output)
	case command.code == 1 && !skipHooks:
		return stopped(branch.ProblemCommitHook, "A hook stopped the commit.", output)
	}
	return stopped(branch.ProblemCommit, "Git could not commit.", output)
}

// Squash makes the commit without touching anything, and then moves the branch.
func (Branches) Squash(ctx context.Context, w worktree.Worktree, head, parent string, message branch.Message) error {
	args := []string{"commit-tree", head + "^{tree}", "-p", parent, "-F", "-"}
	// Unlike git commit, it does not look at this setting.
	signs, err := optional(run(ctx, w.Folder, "config", "--type=bool", "--get", "commit.gpgSign"))
	if err != nil {
		return err
	}
	if signs == "true" {
		args = append(args, "-S")
	}
	made, err := step(ctx, w, message.Text(), args...)
	if err != nil {
		return commitProblem(err, true)
	}
	_, err = step(ctx, w, "", "update-ref", "-m", "squash", headRefs+w.Branch, strings.TrimSpace(made), head)
	return commitProblem(err, true)
}

// ResetTo moves the branch and leaves every file as it is.
func (Branches) ResetTo(ctx context.Context, w worktree.Worktree, commit string) error {
	_, err := step(ctx, w, "", "reset", "--mixed", "--quiet", commit)
	return commitProblem(err, true)
}

// MessageOf returns a commit's message as it is, with what hooks have added.
func (Branches) MessageOf(ctx context.Context, w worktree.Worktree, commit string) (branch.Message, error) {
	out, err := run(ctx, w.Folder, "log", "-1", "--no-show-signature", "--encoding=UTF-8", "--format=%B", commit, "--")
	subject, body, _ := strings.Cut(strings.TrimSpace(out), "\n")
	return branch.Message{Subject: subject, Body: strings.TrimSpace(body)}, refused(err)
}

// HeadOf returns the commit that the worktree is at.
func (Branches) HeadOf(ctx context.Context, w worktree.Worktree) (string, error) {
	return commitOf(ctx, w.Folder, "HEAD")
}

var rejected = regexp.MustCompile(`(?m)^!\t[^\t]*\t\[(remote )?rejected\] ?(?:\((.*)\))?`)

// Push always names the commit that it replaces. Without it, Git would trust what it last
// heard of origin, which any fetch changes.
func (Branches) Push(ctx context.Context, w worktree.Worktree, origin string, force, skipHooks bool) error {
	ref := headRefs + w.Branch
	head, err := commitOf(ctx, w.Folder, ref)
	if err != nil {
		return err
	}
	// A server that says nothing for a minute is given up.
	args := []string{"-c", "http.lowSpeedLimit=1", "-c", "http.lowSpeedTime=60", "push", "--porcelain"}
	if force || origin == "" {
		args = append(args, "--force-with-lease="+ref+":"+origin)
	}
	if skipHooks {
		args = append(args, "--no-verify")
	}
	_, err = step(ctx, w, "", append(args, "origin", ref+":"+ref)...)
	if err == nil {
		// Git does it itself, unless the repository is set to fetch only some branches.
		_, err = step(ctx, w, "", "update-ref", originRefs+w.Branch, head)
		return refused(err)
	}
	var command *commandError
	if !errors.As(err, &command) {
		return err
	}
	reason := rejected.FindStringSubmatch(command.stdout)
	switch {
	case reason != nil && reason[1] == "": // Git itself saw that something else is there.
		return &branch.StoppedError{OriginMoved: true, Problem: branch.Problem{
			Kind: branch.ProblemPush, Message: "Origin has changed since Minke last looked, so nothing was pushed.", Output: command.output,
		}}
	case reason != nil:
		return stopped(branch.ProblemPush, "Origin refused the push: "+reason[2]+".", command.output)
	case command.code == 1 && !skipHooks:
		return stopped(branch.ProblemPushHook, "A hook stopped the push.", command.output+"\n"+command.stdout)
	}
	return stopped(branch.ProblemPush, "Git could not push.", command.output)
}

// Fetch asks origin about this one branch.
func (Branches) Fetch(ctx context.Context, w worktree.Worktree) error {
	ref := originRefs + w.Branch
	_, err := step(ctx, w, "", "-c", "http.lowSpeedLimit=1", "-c", "http.lowSpeedTime=60",
		"fetch", "--quiet", "--no-tags", "origin", "+"+headRefs+w.Branch+":"+ref)
	var command *commandError
	if errors.As(err, &command) && strings.Contains(command.output, "couldn't find remote ref") {
		_, err = step(ctx, w, "", "update-ref", "-d", ref) // Somebody has deleted it there.
	}
	return refused(err)
}

// RebaseOntoOrigin puts our commits on top of origin's.
func (Branches) RebaseOntoOrigin(ctx context.Context, w worktree.Worktree) error {
	_, err := step(ctx, w, "", "-c", "core.hooksPath=/dev/null", "-c", "rebase.autoStash=false", "-c", "rebase.updateRefs=false",
		"rebase", "--quiet", "--rebase-merges", originRefs+w.Branch)
	return giveUp(ctx, w, err, "rebase")
}

// CherryPick copies commits, the oldest first. One whose changes are here already is
// left out.
func (Branches) CherryPick(ctx context.Context, w worktree.Worktree, commits []string) error {
	pick := func(args ...string) error {
		_, err := step(ctx, w, "", append([]string{"-c", "core.hooksPath=/dev/null", "cherry-pick"}, args...)...)
		return err
	}
	err := pick(commits...)
	// Only a newer Git has --empty=drop.
	for range commits {
		var command *commandError
		if !errors.As(err, &command) || !strings.Contains(command.output, "cherry-pick is now empty") {
			break
		}
		err = pick("--skip")
	}
	return giveUp(ctx, w, err, "cherry-pick")
}

// giveUp takes back a rebase or a cherry-pick that has stopped.
func giveUp(ctx context.Context, w worktree.Worktree, err error, operation string) error {
	var command *commandError
	if !errors.As(err, &command) {
		return err
	}
	unmerged, listErr := run(ctx, w.Folder, "diff", "--name-only", "--diff-filter=U", "-z")
	if operationIn(w) {
		if _, abortErr := step(ctx, w, "", operation, "--abort"); abortErr != nil {
			return errors.Join(err, abortErr)
		}
	}
	if listErr != nil {
		return listErr
	}
	files := strings.Split(strings.TrimSuffix(unmerged, "\x00"), "\x00")
	if unmerged == "" {
		return stopped(branch.ProblemCommit, "Git could not bring it in. Nothing was changed.", command.output)
	}
	const named = 3
	words := "`" + strings.Join(files[:min(len(files), named)], "`, `") + "`"
	if len(files) > named {
		words += fmt.Sprintf(" and %d more", len(files)-named)
	}
	return stopped(branch.ProblemConflict, words, command.output)
}

// CleanUp ends what a step has left here. The person may have worked in a terminal since,
// so it takes back only what can be told to be from the step.
func (Branches) CleanUp(ctx context.Context, w worktree.Worktree, step branch.UnfinishedStep) error {
	if err := endLeftoverSteps(ctx, w); err != nil {
		return err
	}
	common := filepath.Dir(filepath.Dir(w.Registration))
	for _, lock := range []string{
		filepath.Join(w.Registration, "index.lock"), filepath.Join(w.Registration, "HEAD.lock"),
		filepath.Join(common, headRefs+w.Branch+".lock"),
	} {
		info, err := os.Lstat(lock)
		if err != nil || info.ModTime().Before(step.Began.Truncate(time.Second)) || info.ModTime().After(step.Began.Add(branch.StepTimeout)) {
			continue
		}
		if err := os.Remove(lock); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	if step.Kind != branch.StepBringIn {
		return nil // No other step begins a rebase or a cherry-pick.
	}
	operation, err := operationFrom(ctx, w, step.Head)
	if err != nil || operation == "" {
		return err
	}
	_, err = run(ctx, w.Folder, operation, "--abort")
	return refused(err)
}

// operationFrom returns the rebase or cherry-pick that began at head, or "".
func operationFrom(ctx context.Context, w worktree.Worktree, head string) (string, error) {
	beganAt := func(file string) bool {
		content, err := os.ReadFile(filepath.Join(w.Registration, file)) //nolint:gosec // Git's own file.
		return err == nil && head != "" && strings.TrimSpace(string(content)) == head
	}
	switch {
	case beganAt("rebase-merge/orig-head"):
		return "rebase", nil
	case beganAt("sequencer/head"):
		return "cherry-pick", nil
	case exists(filepath.Join(w.Registration, "sequencer")), !exists(filepath.Join(w.Registration, "CHERRY_PICK_HEAD")):
		return "", nil
	}
	// A single commit has no sequencer, and has not moved the branch yet.
	at, err := commitOf(ctx, w.Folder, "HEAD")
	if err != nil || at != head {
		return "", err
	}
	return "cherry-pick", nil
}

// endLeftoverSteps kills every Git of a step in this worktree with its hooks, which are in
// its process group. The group's number is that of Git itself, so that nothing that only
// mentions the mark is meant.
func endLeftoverSteps(ctx context.Context, w worktree.Worktree) error {
	for {
		out, err := exec.CommandContext(ctx, "ps", "-axww", "-o", "pid=,pgid=,command=").Output()
		if err != nil {
			return fmt.Errorf("list the processes: %w", err)
		}
		found := false
		for line := range strings.Lines(string(out)) {
			fields := strings.Fields(line)
			if len(fields) < 3 || fields[0] != fields[1] || filepath.Base(fields[2]) != "git" ||
				!strings.Contains(line, " "+stepMark(w)+" ") {
				continue
			}
			if group, err := strconv.Atoi(fields[0]); err == nil && group > 1 {
				found = true
				_ = syscall.Kill(-group, syscall.SIGKILL) // It may have ended by itself.
			}
		}
		if !found {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

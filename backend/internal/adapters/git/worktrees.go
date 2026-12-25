package git

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/cgund98/minke/backend/internal/domain/project"
	"github.com/cgund98/minke/backend/internal/domain/worktree"
)

const (
	minkeFolder     = ".minke"
	worktreesFolder = "worktrees"
	// A repository can track these two files in .minke, and no others.
	sandboxFile = "sandbox.toml"
	ignoreFile  = ".gitignore"
	// defaultIgnoreRules hide everything in .minke but the settings of the sandboxes.
	defaultIgnoreRules = "*\n!" + sandboxFile + "\n"
	// statusTimeout is for commands that read every file of a worktree.
	statusTimeout = time.Minute
	headRefs      = "refs/heads/"
)

// Worktrees is the worktree.Git for this computer.
type Worktrees struct{}

var _ worktree.Git = Worktrees{}

// refused turns what Git refused into an error that the domain knows.
func refused(err error) error {
	var command *commandError
	if errors.As(err, &command) {
		return &worktree.RefusedError{Reason: command.message, Output: command.output}
	}
	return err
}

func isRefusal(err error) bool { return errors.As(err, new(*commandError)) }

// CheckBranchName asks Git about a name.
func (Worktrees) CheckBranchName(ctx context.Context, name string) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	_, err := run(ctx, os.TempDir(), "check-ref-format", "--branch", name)
	if isRefusal(err) {
		return worktree.ErrBranchName
	}
	return err
}

// FindBranchInTheWay compares without case, because many disks do: there, Feat and
// feat are one file.
func (Worktrees) FindBranchInTheWay(ctx context.Context, repository, name string) (string, error) {
	names, err := listBranches(ctx, repository)
	if err != nil {
		return "", err
	}
	for _, branch := range names {
		first, _, _ := strings.Cut(branch, "/") // name itself has no slash.
		if strings.EqualFold(first, name) {
			return branch, nil
		}
	}
	return "", nil
}

func listBranches(ctx context.Context, repository string) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	out, err := run(ctx, repository, "for-each-ref", "--sort=-committerdate", "--format=%(refname)", headRefs)
	if err != nil {
		return nil, refused(err)
	}
	var names []string
	for line := range strings.Lines(out) {
		names = append(names, strings.TrimPrefix(strings.TrimSuffix(line, "\n"), headRefs))
	}
	return names, nil
}

// ResolveBranch returns the commit of a local branch.
func (Worktrees) ResolveBranch(ctx context.Context, repository, branch string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	// Unlike rev-parse, it takes nothing but the name of a branch.
	if _, err := run(ctx, repository, "show-ref", "--verify", "--quiet", headRefs+branch); isRefusal(err) {
		return "", worktree.ErrNoBaseBranch
	} else if err != nil {
		return "", err
	}
	return commitOf(ctx, repository, headRefs+branch)
}

// commitOf returns the commit of a full ref, or "" when there is none.
func commitOf(ctx context.Context, repository, ref string) (string, error) {
	return call{folder: repository}.commitOf(ctx, ref)
}

// commitIn is commitOf in a worktree, which has a HEAD of its own.
func commitIn(ctx context.Context, w worktree.Worktree, ref string) (string, error) {
	return callIn(w).commitOf(ctx, ref)
}

func (c call) commitOf(ctx context.Context, ref string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	c.args = []string{"rev-parse", "--verify", "--quiet", "--end-of-options", ref + "^{commit}"}
	out, err := c.run(ctx)
	if isRefusal(err) {
		return "", nil
	}
	return strings.TrimSpace(out), err
}

// Branches lists the local branches. By default work starts from origin's own default,
// or else from what the project has checked out.
func (Worktrees) Branches(ctx context.Context, repository string) (names []string, byDefault string, err error) {
	names, err = listBranches(ctx, repository)
	if err != nil {
		return nil, "", err
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	for _, symbolic := range []struct{ ref, prefix string }{
		{"refs/remotes/origin/HEAD", "refs/remotes/origin/"}, {"HEAD", headRefs},
	} {
		out, err := run(ctx, repository, "symbolic-ref", "--quiet", symbolic.ref)
		if err != nil && !isRefusal(err) {
			return nil, "", err
		}
		name, ok := strings.CutPrefix(strings.TrimSpace(out), symbolic.prefix)
		for _, branch := range names {
			if ok && branch == name {
				return names, name, nil
			}
		}
	}
	if len(names) > 0 {
		byDefault = names[0]
	}
	return names, byDefault, nil
}

// PrepareFolders makes .minke/worktrees in a project.
func (g Worktrees) PrepareFolders(ctx context.Context, repository string) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	tracked, err := run(ctx, repository, "ls-files", "-z", "--", minkeFolder)
	if err != nil {
		return refused(err)
	}
	top := filepath.Join(repository, minkeFolder)
	for file := range strings.SplitSeq(tracked, "\x00") {
		if file != "" && file != minkeFolder+"/"+sandboxFile && file != minkeFolder+"/"+ignoreFile {
			return unusable("Minke keeps worktrees in %s, but the repository has files of its own there.", top)
		}
	}
	for _, folder := range []string{top, filepath.Join(top, worktreesFolder)} {
		info, err := os.Lstat(folder)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			if err := os.Mkdir(folder, 0o755); err != nil && !errors.Is(err, fs.ErrExist) { //nolint:gosec // As the rest of the repository.
				return unusable("Minke cannot make the folder %s.", folder)
			}
		case err != nil:
			return unusable("Minke cannot read the folder %s.", folder)
		case !info.IsDir(): // Also a link, which could lead out of the project.
			return unusable("Minke keeps worktrees in %s, but that is not a folder.", folder)
		}
	}
	return g.KeepIgnored(repository)
}

func unusable(format string, args ...any) error {
	return &project.UnusableFolderError{Message: fmt.Sprintf(format, args...)}
}

// KeepIgnored writes the default .minke/.gitignore when there is none. It ignores
// everything there, itself included, but not the settings of the sandboxes: a project can
// commit them. A file that exists is the user's, and stays as it is.
// It does nothing where there are no worktrees.
func (Worktrees) KeepIgnored(repository string) error {
	top := filepath.Join(repository, minkeFolder)
	if info, err := os.Lstat(filepath.Join(top, worktreesFolder)); err != nil || !info.IsDir() {
		return nil
	}
	rule := filepath.Join(top, ignoreFile)
	info, err := os.Lstat(rule)
	switch {
	case err == nil && !info.Mode().IsRegular():
		return unusable("Minke needs the file %s, but something else is there.", rule)
	case err == nil:
		return nil
	case !errors.Is(err, fs.ErrNotExist):
		return err
	}
	// O_EXCL, because the user can save a file of their own since the look above.
	file, err := os.OpenFile(rule, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644) //nolint:gosec // As the rest of the repository.
	if errors.Is(err, fs.ErrExist) {
		return nil
	} else if err != nil {
		return err
	}
	_, err = file.WriteString(defaultIgnoreRules)
	if err = errors.Join(err, file.Close()); err != nil {
		// Half a file would count as the user's from now on.
		return errors.Join(err, os.Remove(rule))
	}
	return nil
}

// Occupied also sees a link that leads nowhere.
func (Worktrees) Occupied(path string) bool {
	_, err := os.Lstat(path)
	return !errors.Is(err, fs.ErrNotExist)
}

// Create runs git worktree add. Its row says that nobody has worked in the worktree
// yet, so what an earlier try left can go.
func (g Worktrees) Create(ctx context.Context, w worktree.Worktree) (string, error) {
	commit, err := commitOf(ctx, w.Repository, headRefs+w.Branch)
	if err != nil {
		return "", err
	}
	if commit != "" && commit != w.BaseCommit {
		return "", &worktree.RefusedError{Reason: "The branch " + w.Branch + " has other commits already. Minke did not make it."}
	}
	args := []string{w.Folder, w.Branch}
	if commit == "" {
		// Without --no-track, a branch from origin's would be pushed there.
		args = []string{"--no-track", "-b", w.Branch, w.Folder, w.BaseCommit}
	}
	return g.add(ctx, w, args)
}

// AddFromBranch adds a worktree again whose registration is gone too.
func (g Worktrees) AddFromBranch(ctx context.Context, w worktree.Worktree) (string, error) {
	return g.add(ctx, w, []string{w.Folder, w.Branch})
}

func (g Worktrees) add(ctx context.Context, w worktree.Worktree, args []string) (string, error) {
	if err := g.PrepareFolders(ctx, w.Repository); err != nil {
		return "", &worktree.RefusedError{Reason: err.Error()}
	}
	if err := g.clearLeftover(ctx, w); err != nil {
		return "", err
	}
	// A lock keeps git worktree prune, git gc, and git worktree remove --force from
	// taking it away. Hooks are off: a post-checkout hook that fails would look like a
	// checkout that did.
	args = append([]string{"-c", "core.hooksPath=/dev/null", "worktree", "add", "--lock", "--reason", "Used by Minke"}, args...)
	if _, err := run(ctx, w.Repository, args...); err != nil {
		return "", refused(err)
	}
	// Git has just made the folder, and no agent was in it yet.
	registration, err := run(ctx, w.Folder, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return "", refused(err)
	}
	w.Registration = strings.TrimSuffix(registration, "\n")
	if connected, err := g.connected(ctx, w); err != nil || !connected {
		return "", errors.Join(err, &worktree.RefusedError{Reason: "Git did not create the worktree in " + w.Folder + "."})
	}
	return w.Registration, nil
}

// clearLeftover removes what Git lists as a worktree at this path. Anything else that
// is there is not ours.
func (g Worktrees) clearLeftover(ctx context.Context, w worktree.Worktree) error {
	listed, err := listWorktrees(ctx, w.Repository)
	if err != nil {
		return err
	}
	for _, entry := range listed {
		if !samePath(entry.folder, w.Folder) {
			continue
		}
		g.dropEmpty(w.Folder)
		if _, err := g.UnlockGitFile(w); err != nil {
			return err
		}
		if _, err := run(ctx, w.Repository, "worktree", "remove", "--force", "--force", entry.folder); err != nil {
			return refused(err)
		}
	}
	if g.content(w.Folder) != worktree.ContentNothing {
		return &worktree.RefusedError{Reason: "Another folder is at " + w.Folder + ". Move it away first."}
	}
	return nil
}

// dropEmpty deletes an empty folder. Git would refuse it as a worktree, because it has
// no .git file, but not one that is missing.
func (g Worktrees) dropEmpty(folder string) {
	if g.content(folder) == worktree.ContentNothing {
		_ = os.Remove(folder)
	}
}

type listedWorktree struct{ folder, branch string }

func listWorktrees(ctx context.Context, repository string) (all []listedWorktree, err error) {
	out, err := run(ctx, repository, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return nil, refused(err)
	}
	for field := range strings.SplitSeq(out, "\x00") {
		if folder, ok := strings.CutPrefix(field, "worktree "); ok {
			all = append(all, listedWorktree{folder: folder})
		} else if branch, ok := strings.CutPrefix(field, "branch "+headRefs); ok && len(all) > 0 {
			all[len(all)-1].branch = branch
		}
	}
	return all, nil
}

// samePath compares paths of which the last part may not exist. Git resolves links in
// the folders above.
func samePath(a, b string) bool { return resolved(a) == resolved(b) }

func resolved(path string) string {
	path = filepath.Clean(path)
	if parent, err := filepath.EvalSymlinks(filepath.Dir(path)); err == nil {
		return filepath.Join(parent, filepath.Base(path))
	}
	return path
}

// Glance looks at the disk only.
func (g Worktrees) Glance(w worktree.Worktree) worktree.Glance {
	_, repositoryErr := os.Stat(filepath.Join(w.Repository, ".git"))
	_, fileErr := os.Lstat(filepath.Join(w.Folder, ".git"))
	return worktree.Glance{RepositoryPresent: repositoryErr == nil, Content: g.content(w.Folder), HasGitFile: fileErr == nil}
}

func (Worktrees) content(folder string) worktree.Content {
	info, err := os.Lstat(folder)
	switch {
	case err != nil:
		return worktree.ContentNothing
	case !info.IsDir():
		return worktree.ContentNotAFolder
	}
	file, err := os.Open(folder) //nolint:gosec // The worktree's own path.
	if err != nil {
		return worktree.ContentFiles // It may not be read, so it is not empty for sure.
	}
	defer func() { _ = file.Close() }()
	if names, _ := file.Readdirnames(1); len(names) == 0 {
		return worktree.ContentNothing
	}
	return worktree.ContentFiles
}

// Inspect asks Git what is at the worktree's place.
func (g Worktrees) Inspect(ctx context.Context, w worktree.Worktree) (worktree.Facts, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	facts := worktree.Facts{Glance: g.Glance(w)}
	if !facts.RepositoryPresent {
		return facts, nil
	}
	if place := registeredPlace(w.Registration); place != "" {
		facts.Registered = samePath(place, w.Folder)
		if !facts.Registered && g.content(place) != worktree.ContentNothing {
			facts.MovedTo = place
		}
	}
	var err error
	if facts.Content == worktree.ContentFiles && facts.HasGitFile {
		facts.Connected, err = g.connected(ctx, w)
		if err != nil || facts.Connected {
			return facts, err
		}
	}
	commit, err := commitOf(ctx, w.Repository, headRefs+w.Branch)
	if err != nil || commit == "" {
		return facts, err
	}
	facts.BranchExists = true
	listed, err := listWorktrees(ctx, w.Repository)
	for _, entry := range listed {
		if entry.branch == w.Branch && !samePath(entry.folder, w.Folder) && g.content(entry.folder) != worktree.ContentNothing {
			facts.BranchUsedAt = entry.folder
		}
	}
	return facts, err
}

// registeredPlace returns the folder that a registration belongs to, or "".
func registeredPlace(registration string) string {
	if registration == "" {
		return ""
	}
	file, err := os.ReadFile(filepath.Join(registration, "gitdir")) //nolint:gosec // Git's own folder.
	if err != nil {
		return ""
	}
	place := strings.TrimSpace(string(file))
	if !filepath.IsAbs(place) { // With worktree.useRelativePaths.
		place = filepath.Join(registration, place)
	}
	return filepath.Dir(place)
}

// connected says whether the folder is still this worktree, and Git can use it.
func (Worktrees) connected(ctx context.Context, w worktree.Worktree) (bool, error) {
	out, err := runIn(ctx, w, "rev-parse", "--path-format=absolute", "--show-toplevel", "--absolute-git-dir")
	if isRefusal(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	top, registration, _ := strings.Cut(strings.TrimSuffix(out, "\n"), "\n")
	for _, pair := range [][2]string{{top, w.Folder}, {registration, w.Registration}} {
		if same, err := sameFolder(pair[0], pair[1]); err != nil || !same {
			return false, nil //nolint:nilerr // A folder that is gone is not the same.
		}
	}
	return true, nil
}

// WriteGitFile connects a folder to its registration again. The format is documented in
// gitrepository-layout. "git worktree repair" cannot do it without the file.
func (Worktrees) WriteGitFile(w worktree.Worktree) error {
	return writeGitFile(w.Folder, w.Registration)
}

func writeGitFile(folder, registration string) error {
	file, err := os.OpenFile(filepath.Join(folder, ".git"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644) //nolint:gosec // As Git does.
	if err != nil {
		return err
	}
	_, err = file.WriteString(gitFilePrefix + registration + "\n")
	return errors.Join(err, file.Close())
}

const gitFilePrefix = "gitdir: "

// pointsTo says whether the .git file of a folder names the registration, in one of the two
// ways in which Git writes it. It reads the file itself: Git would follow it, and an agent may
// have changed it. Another path to the same folder will not do, as it can have a link in it
// that leads elsewhere later.
func pointsTo(folder, registration string) bool {
	target := readGitFile(folder)
	if target == "" {
		return false
	}
	if filepath.IsAbs(target) {
		return target == registration
	}
	resolvedFolder, err := filepath.EvalSymlinks(folder)
	if err != nil {
		return false
	}
	relative, err := filepath.Rel(resolvedFolder, registration) // With worktree.useRelativePaths.
	return err == nil && target == relative
}

// gitFileTarget returns the full path of the folder that a .git file names, or "" when there
// is no such file.
func gitFileTarget(folder string) string {
	target := readGitFile(folder)
	if target == "" || filepath.IsAbs(target) {
		return target
	}
	return filepath.Join(folder, target)
}

// readGitFile returns what a .git file names, as it is written there, or "".
func readGitFile(folder string) string {
	path := filepath.Join(folder, ".git")
	if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() || info.Size() > 4096 {
		return ""
	}
	content, err := os.ReadFile(path) //nolint:gosec // Its size is known, and only a path is taken from it.
	if err != nil {
		return ""
	}
	target, ok := strings.CutPrefix(strings.TrimSpace(string(content)), gitFilePrefix)
	if !ok {
		return ""
	}
	return target
}

// RestoreFromIndex makes the folder beside its place and then moves it there, so that
// one that was cut off never looks like a worktree with deleted files. The variables
// keep Git from writing the passing place into the registration.
func (g Worktrees) RestoreFromIndex(ctx context.Context, w worktree.Worktree) error {
	if err := g.PrepareFolders(ctx, w.Repository); err != nil {
		return &worktree.RefusedError{Reason: err.Error()}
	}
	// No branch and so no session can have this name.
	passing := filepath.Join(filepath.Dir(w.Folder), "..restoring-"+filepath.Base(w.Folder))
	if err := os.RemoveAll(passing); err != nil {
		return err
	}
	if err := os.Mkdir(passing, 0o755); err != nil { //nolint:gosec // As Git does.
		return err
	}
	defer func() { _ = os.RemoveAll(passing) }() // Gone by then, if all went well.
	// Without a folder nobody uses the index, so a lock is what a crash has left.
	if err := os.Remove(filepath.Join(w.Registration, "index.lock")); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	checkout := call{
		folder: passing, args: []string{"checkout-index", "--all", "--index"},
		env: []string{"GIT_DIR=" + w.Registration, "GIT_WORK_TREE=" + passing},
	}
	if _, err := checkout.run(ctx); err != nil {
		return refused(err)
	}
	if err := writeGitFile(passing, w.Registration); err != nil {
		return err
	}
	if err := os.Rename(passing, w.Folder); err != nil { // Over an empty folder at most.
		return &worktree.RefusedError{Reason: "Another folder is at " + w.Folder + ". Move it away first."}
	}
	return nil
}

// Remove looks once more for changes, unlocks a worktree, and lets Git remove it. If it
// refuses, the worktree stays as it was.
func (g Worktrees) Remove(ctx context.Context, w worktree.Worktree, force bool) error {
	listed, err := listWorktrees(ctx, w.Repository)
	if err != nil {
		return err
	}
	for _, entry := range listed {
		if !samePath(entry.folder, w.Folder) {
			continue
		}
		g.dropEmpty(w.Folder)
		if !force {
			losses, err := g.CountLosses(ctx, w)
			if err != nil {
				return err
			}
			if losses.Any() {
				return &worktree.RefusedError{Reason: "The worktree has changes that would be lost."}
			}
		}
		wasLocked, err := g.UnlockGitFile(w) // Or Git deletes all files but this one.
		if err != nil {
			return err
		}
		_, _ = run(ctx, w.Repository, "worktree", "unlock", entry.folder) // It may not be locked.
		// Without --force, Git would look for changes itself, and read the .git file for that.
		// It also refuses every worktree with submodules.
		if _, err := run(ctx, w.Repository, "worktree", "remove", "--force", entry.folder); err != nil {
			_, _ = run(context.WithoutCancel(ctx), w.Repository, "worktree", "lock", "--reason", "Used by Minke", entry.folder)
			err = refused(err)
			if wasLocked {
				err = errors.Join(err, g.LockGitFile(w))
			}
			return err
		}
	}
	refs, err := setAsideIn(ctx, w)
	if err != nil {
		return err
	}
	for _, ref := range append(refs, carryRefs+w.SessionID, messageRefs+w.SessionID) {
		if err := dropRef(ctx, w, ref); err != nil {
			return err
		}
	}
	return nil
}

// setAsideIn returns the refs of everything that was set aside in a session and is not back.
func setAsideIn(ctx context.Context, w worktree.Worktree) ([]string, error) {
	out, err := run(ctx, w.Repository, "for-each-ref", "--format=%(refname)", setAsideRefs+w.SessionID+"/")
	return strings.Fields(out), refused(err)
}

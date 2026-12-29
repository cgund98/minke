package skill

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Meta is what a SKILL.md says about itself, in its frontmatter.
type Meta struct {
	Name         string // May be empty: then the folder's name is the skill's.
	Description  string
	ArgumentHint string
	// Hidden is "user-invocable: false": the picker never offers it.
	Hidden bool
	// ModelOnly is "disable-model-invocation: true": only a person starts it.
	ModelOnly bool
	// Problems are what is wrong with the file. They do not stop the skill.
	Problems []string
}

// Disk is what the skills need from this computer.
type Disk interface {
	// RealPath follows links. It returns an error that is fs.ErrNotExist for what is not
	// there. IsDir says what the real path is.
	RealPath(path string) (resolved string, isDir bool, err error)
	// ReadMeta reads the beginning of a SKILL.md.
	ReadMeta(file string) (Meta, error)
	// ReadText reads at most limit bytes from the start of a SKILL.md.
	ReadText(file string, limit int) (string, error)
	// Children lists the folders in a folder, by name, with links followed, that hold a
	// SKILL.md.
	Children(folder string) ([]string, error)
	// Markdown lists the files in a folder whose names end in .md, by name, with links
	// followed. Folders are left out.
	Markdown(folder string) ([]string, error)
	// Subfolders lists the folders in a folder, by name, with links followed.
	Subfolders(folder string) ([]string, error)
	// CountFiles counts the files in a folder and its subfolders, and stops after limit. It
	// follows no links, and gives up after a short time: more is true then.
	CountFiles(folder string, limit int) (n int, more bool)
}

// Environment is where the checks need to know about this computer.
type Environment struct {
	Home string
	// AppPath is Minke's own folder, which holds the token.
	AppPath string
	// ProjectFolders lists the folders of all projects.
	ProjectFolders func(ctx context.Context) ([]string, error)
}

// Resolver finds the skills that settings name.
type Resolver struct {
	disk Disk
	env  Environment
}

// NewResolver returns a Resolver.
func NewResolver(disk Disk, env Environment) *Resolver { return &Resolver{disk: disk, env: env} }

// Listed is a skill that a setting names, found on this computer, and to be mounted.
type Listed struct {
	// Name is what the CLI calls it: the frontmatter's name, else the folder's.
	Name string
	// MountName is the name of the folder that it is mounted as. It is Name unless that
	// cannot be a folder's name.
	MountName string
	// Slug names the container, for people. Skills of one container share it.
	Slug string
	// Container is the real folder that holds the skill's folder.
	Container string
	// Folder is the real folder of the skill, with everything beside SKILL.md.
	Folder string
	File   string // The real SKILL.md.
	Entry  Entry
	Meta   Meta
	// Warnings are shown to people, and do not stop the skill.
	Warnings []string
}

// Skipped is an entry that has no skill to mount, and why.
type Skipped struct {
	Entry   Entry
	Problem string
}

// Result is what the entries came to.
type Result struct {
	Listed  []Listed
	Skipped []Skipped
}

// ManyFiles is the number of files in a skill's folder above which a person is warned.
const ManyFiles = 500

// ManyFilesWarning is the warning for a folder with more than ManyFiles files.
func ManyFilesWarning(folder string) string {
	return "skills: " + folder + " holds more than 500 files, and the agent can read all of them. " +
		"Is this the folder of one skill? A skill's files should be in a folder of their own."
}

var (
	mountNameOK = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
	unsafeName  = regexp.MustCompile(`[^A-Za-z0-9._-]+`)
	credentials = []string{".ssh", ".aws", ".gnupg", ".kube", ".docker", ".config", ".netrc"}
)

// Loaded are the folders of skills that Claude reads by itself.
func (r *Resolver) Loaded(projectFolder string) []string {
	loaded := []string{filepath.Join(r.env.Home, ".claude", "skills")}
	if projectFolder != "" {
		loaded = append(loaded, filepath.Join(projectFolder, ".claude", "skills"))
	}
	return loaded
}

// Check says whether one entry may be used. A file that is not there is fine.
func (r *Resolver) Check(ctx context.Context, projectFolder string, e Entry) error {
	_, _, err := r.locate(ctx, projectFolder, e)
	return err
}

// locate returns the real folder of an entry, or "" when there is none, after it checked
// everything that makes an entry refused. missing is why there is none.
func (r *Resolver) locate(ctx context.Context, projectFolder string, e Entry) (folder, missing string, err error) {
	full, err := Expand(e, r.env.Home, projectFolder)
	if err != nil {
		return "", "", err
	}
	guards, err := r.guards(ctx)
	if err != nil {
		return "", "", err
	}
	// What is written is refused also when nothing is there yet.
	if err := guards.refused(e, full, false); err != nil {
		return "", "", err
	}
	actual, isDir, err := r.disk.RealPath(full)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "", "not found", nil
	case err != nil:
		return "", "", err
	case !isDir:
		return "", "", e.refuse(CodeNotASkill, "%s has to be a folder of %s.", e.Path, e.many())
	}
	if e.FromProject && !strings.HasPrefix(e.Path, "~") && !strings.HasPrefix(e.Path, "$HOME") {
		if root, _, err := r.disk.RealPath(projectFolder); err == nil && !inside(actual, root) {
			return "", "", e.refuse(CodeOutside, "%s leaves the project. Use a path inside the project, or one that starts with ~/.", e.Path)
		}
	}
	if err := guards.refused(e, actual, actual != full); err != nil {
		return "", "", err
	}
	return actual, "", nil
}

// ScanDepth is how many levels of folders below a listed folder are searched for skills.
const ScanDepth = 2

// MaxVisited is how many folders one entry may have looked into. It keeps a folder with
// very many folders from taking long.
const MaxVisited = 2000

// MaxFound is how many skills one entry can have.
const MaxFound = 200

// scan finds the folders with a SKILL.md in a folder, and in the folders below it, down to
// ScanDepth levels. A skill's own folder is not searched: what is in it belongs to the skill.
func (r *Resolver) scan(folder string, depth int, found *[]string, visited *int) {
	if *visited++; depth > ScanDepth || len(*found) >= MaxFound || *visited > MaxVisited {
		return
	}
	with, err := r.disk.Children(folder)
	if err != nil {
		return
	}
	for _, name := range with {
		if len(*found) < MaxFound {
			*found = append(*found, filepath.Join(folder, name))
		}
	}
	others, err := r.disk.Subfolders(folder)
	if err != nil {
		return
	}
	for _, name := range others {
		if !slices.Contains(with, name) {
			r.scan(filepath.Join(folder, name), depth+1, found, visited)
		}
	}
}

// Resolve finds the skills that the entries name, in order. Each entry is a folder, which is
// searched for skills. An entry that is refused is an error, and nothing is returned. A skill in
// a folder that Claude reads by itself, such as ~/.claude/skills, is not listed again.
func (r *Resolver) Resolve(ctx context.Context, projectFolder string, entries []Entry) (Result, error) {
	var out Result
	var realLoaded []string
	for _, folder := range r.Loaded(projectFolder) {
		if actual, _, err := r.disk.RealPath(folder); err == nil {
			realLoaded = append(realLoaded, actual)
		}
	}
	guards, err := r.guards(ctx)
	if err != nil {
		return Result{}, err
	}
	slugs := map[string]string{} // container -> slug
	taken := map[string]bool{}   // slug -> in use
	seen := map[string]bool{}    // folder -> listed
	for _, e := range entries {
		container, missing, err := r.locate(ctx, projectFolder, e)
		if err != nil {
			return Result{}, err
		}
		if missing != "" {
			out.Skipped = append(out.Skipped, Skipped{Entry: e, Problem: missing})
			continue
		}
		var found []string
		visited := 0
		r.scan(container, 1, &found, &visited)
		slug, ok := slugs[container]
		if !ok {
			base := Slug(container)
			slug = base
			for n := 2; taken[slug]; n++ {
				slug = base + "-" + strconv.Itoa(n)
			}
			slugs[container], taken[slug] = slug, true
		}
		for _, skillFolder := range found {
			file := filepath.Join(skillFolder, FileName)
			actual, _, err := r.disk.RealPath(file)
			if err != nil {
				continue
			}
			folder := filepath.Dir(actual)
			// A link in the folder can lead anywhere, and is held to the same rules.
			if err := guards.refused(e, folder, true); err != nil {
				return Result{}, err
			}
			if seen[folder] || slices.ContainsFunc(realLoaded, func(l string) bool { return inside(folder, l) }) {
				continue
			}
			seen[folder] = true
			meta, err := r.disk.ReadMeta(actual)
			if err != nil {
				out.Skipped = append(out.Skipped, Skipped{Entry: e, Problem: skillFolder + " cannot be read: " + err.Error()})
				continue
			}
			name, mount, problem := names(meta, filepath.Base(folder))
			if problem != "" {
				out.Skipped = append(out.Skipped, Skipped{Entry: e, Problem: problem})
				continue
			}
			if i := slices.IndexFunc(out.Listed, func(l Listed) bool { return l.Slug == slug && l.MountName == mount }); i >= 0 {
				out.Skipped = append(out.Skipped, Skipped{Entry: e, Problem: "also named " + name + " in " + out.Listed[i].Folder})
				continue
			}
			listed := Listed{Name: name, MountName: mount, Slug: slug, Container: container, Folder: folder, File: actual, Entry: e, Meta: meta}
			if n, more := r.disk.CountFiles(folder, ManyFiles+1); more || n > ManyFiles {
				listed.Warnings = append(listed.Warnings, ManyFilesWarning(folder))
			}
			out.Listed = append(out.Listed, listed)
		}
	}
	return out, nil
}

// names returns what the CLI calls a skill, and the name of the folder that it is mounted
// as. Without a name in the file, the CLI uses the folder's name, so the mount must keep it.
func names(meta Meta, folder string) (name, mount, problem string) {
	name = folder
	if meta.Name != "" {
		name = meta.Name
	}
	switch {
	case mountNameOK.MatchString(name):
		return name, name, ""
	case meta.Name == "":
		return name, "", "the folder's name " + folder + " cannot be mounted. Give the skill a name in its SKILL.md, or rename the folder"
	}
	safe := strings.Trim(unsafeName.ReplaceAllString(meta.Name, "-"), "-.")
	if !mountNameOK.MatchString(safe) {
		safe = strings.Trim(unsafeName.ReplaceAllString(folder, "-"), "-.")
	}
	if !mountNameOK.MatchString(safe) {
		return name, "", "has no name that can be mounted"
	}
	return name, safe, ""
}

// guards are the places that no skill may come from.
type guards struct {
	home, app    string
	projects     []string
	worktreeDirs []string
}

func (r *Resolver) guards(ctx context.Context) (guards, error) {
	g := guards{home: r.real(r.env.Home), app: r.real(r.env.AppPath)}
	if r.env.ProjectFolders == nil {
		return g, nil
	}
	folders, err := r.env.ProjectFolders(ctx)
	if err != nil {
		return g, err
	}
	for _, folder := range folders {
		actual := r.real(folder)
		g.projects = append(g.projects, actual)
		g.worktreeDirs = append(g.worktreeDirs, filepath.Join(actual, ".minke", "worktrees"))
	}
	return g, nil
}

func (r *Resolver) real(path string) string {
	if path == "" {
		return ""
	}
	if actual, _, err := r.disk.RealPath(path); err == nil {
		return actual
	}
	return filepath.Clean(path)
}

// refused checks a folder against the places that never hold a skill. viaLink says that the
// entry led through a link to this folder: then the message says so.
func (g guards) refused(e Entry, folder string, viaLink bool) error {
	err := g.reason(e, filepath.Clean(folder))
	var re *RefusedError
	if err != nil && viaLink && errors.As(err, &re) {
		re.Message += " (" + e.Path + " is a link to " + folder + ".)"
	}
	return err
}

func (g guards) reason(e Entry, folder string) error {
	switch {
	case folder == string(filepath.Separator):
		return e.refuse(CodeRoot, "%s is in the top folder of this computer. Put the %s in a folder of its own.", e.Path, e.one())
	case g.home != "" && folder == g.home:
		return e.refuse(CodeHome, "%s is directly in your home folder, so every file in it would be visible to the agent. Put the %s in a folder of its own.", e.Path, e.one())
	case g.app != "" && (inside(folder, g.app) || inside(g.app, folder)):
		return e.refuse(CodeMinke, "%s is in Minke's own files, which hold your Claude token. %s cannot come from there.", e.Path, e.capMany())
	}
	for _, dir := range g.worktreeDirs {
		if inside(folder, dir) {
			return e.refuse(CodeWorktree, "%s is in a session's worktree, which an agent can change. Use the project's own folder.", e.Path)
		}
	}
	// A folder inside a project is fine, and so is the project's own .agents. What holds a project
	// or its worktrees is not: everything of them would be visible.
	for _, held := range append(slices.Clone(g.projects), g.worktreeDirs...) {
		if folder != held && inside(held, folder) {
			return e.refuse(CodeParent, "%s is in a folder that holds your projects, so all of them would be visible to the agent. Put the %s in a folder of its own.", e.Path, e.one())
		}
	}
	if g.home != "" {
		for _, name := range credentials {
			if dir := filepath.Join(g.home, name); inside(folder, dir) {
				return e.refuse(CodeCredentials, "%s is in ~/%s, where credentials are kept. %s cannot come from there.", e.Path, name, e.capMany())
			}
		}
	}
	return nil
}

// inside says whether a path is the folder, or in it.
func inside(path, folder string) bool {
	if path == folder {
		return true
	}
	return strings.HasPrefix(path, strings.TrimSuffix(folder, string(filepath.Separator))+string(filepath.Separator))
}

// Group says where a skill comes from, for the list that people choose from.
type Group string

// The groups.
const (
	GroupProject Group = "project"
	GroupYours   Group = "yours"
)

// Found is a skill that the CLI reads by itself, from a .claude/skills folder.
type Found struct {
	Name  string
	Group Group
	File  string // The real SKILL.md.
	Meta  Meta
}

// Discover lists the skills in the project's and the user's .claude/skills folders, the
// project's first. A skill with a name that cannot be mounted is still there: the CLI reads it
// where it is.
func (r *Resolver) Discover(projectFolder string) []Found {
	var found []Found
	for i, folder := range r.Loaded(projectFolder) {
		group := GroupYours
		if projectFolder != "" && i == 1 {
			group = GroupProject
		}
		children, err := r.disk.Children(folder)
		if err != nil {
			continue
		}
		for _, child := range children {
			file := filepath.Join(folder, child, FileName)
			// A link in a repository can lead to any file. Where it leads to a place of secrets,
			// the skill is left out, and nothing of it is read.
			if actual, _, err := r.disk.RealPath(file); err != nil || (actual != file && r.secret(actual)) {
				continue
			}
			meta, err := r.disk.ReadMeta(file)
			if err != nil {
				continue
			}
			name := child
			if meta.Name != "" {
				name = meta.Name
			}
			found = append(found, Found{Name: name, Group: group, File: file, Meta: meta})
		}
	}
	// The project's folder comes last in Loaded; the list shows it first.
	slices.SortStableFunc(found, func(a, b Found) int { return strings.Compare(string(a.Group), string(b.Group)) })
	return found
}

// MaxText is how much of a SKILL.md the app shows.
const MaxText = 256 << 10

// Text returns what a SKILL.md says, cut after MaxText bytes.
func (r *Resolver) Text(file string) (string, error) { return r.disk.ReadText(file, MaxText) }

// secret says whether a real path is in Minke's own files, or where credentials are kept.
func (r *Resolver) secret(path string) bool {
	if r.env.AppPath != "" && inside(path, r.real(r.env.AppPath)) {
		return true
	}
	home := r.real(r.env.Home)
	for _, dir := range credentials {
		if inside(path, filepath.Join(home, dir)) {
			return true
		}
	}
	return false
}

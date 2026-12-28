// Package skill knows which skills a session has: the SKILL.md files that the user's and
// the project's settings name, and the folders of Claude's own. It decides what is refused,
// and what each skill is called. It reads no files itself: Disk does.
package skill

import (
	"fmt"
	"path/filepath"
	"strings"
)

// FileName is the name that every skill's file has.
const FileName = "SKILL.md"

// MaxEntries is how many skills each file may name.
const MaxEntries = 50

// Entry is one line of the skills setting.
type Entry struct {
	// Path is as written in the file.
	Path string
	// FromProject says that it comes from a project's file, and not from the user's own.
	FromProject bool
}

// Refusal codes. Each has one fixed message.
const (
	CodeRoot        = "root"
	CodeHome        = "home"
	CodeMinke       = "minke"
	CodeWorktree    = "worktree"
	CodeParent      = "parent"
	CodeCredentials = "credentials"
	CodeOutside     = "outside"
	CodeNotASkill   = "not-a-skill"
	CodeRelative    = "relative"
	CodeAbsolute    = "absolute"
	CodeVariable    = "variable"
	CodeTooMany     = "too-many"
)

// RefusedError says that an entry cannot be used, in a sentence for people. The sentences are
// listed in docs/reference/sandboxes/sandbox-config.md.
type RefusedError struct {
	Code    string
	Entry   string
	Message string
}

func (e *RefusedError) Error() string { return e.Message }

func refuse(code, entry, format string, args ...any) *RefusedError {
	return &RefusedError{Code: code, Entry: entry, Message: "skills: " + fmt.Sprintf(format, args...)}
}

// TooMany is the error for a file with more entries than MaxEntries.
func TooMany(n int) error {
	return refuse(CodeTooMany, "", "there are %d skills, and a file may name %d at most.", n, MaxEntries)
}

// Expand makes the full path of an entry, without looking at the disk. projectFolder is
// where a project's relative paths start.
//
// Only a leading "~" or "$HOME" is expanded. In a project's file, a relative path has to
// stay in the project.
func Expand(e Entry, home, projectFolder string) (string, error) {
	p := e.Path
	switch {
	case p == "" || strings.ContainsRune(p, 0):
		return "", refuse(CodeNotASkill, p, "%q has to be a folder of skills.", p)
	case strings.HasPrefix(p, "~/"):
		return cleanUnder(home, p[2:], e)
	case strings.HasPrefix(p, "$HOME/"):
		return cleanUnder(home, p[len("$HOME/"):], e)
	case p == "~" || p == "$HOME" || strings.HasPrefix(p, "~") || strings.Contains(p, "$"):
		return "", refuse(CodeVariable, p, "%s uses a variable or a user name that does not work. Only ~/ and $HOME/ at the start are understood.", p)
	case filepath.IsAbs(p):
		if e.FromProject {
			return "", refuse(CodeAbsolute, p, "%s is a full path. In a project's file, use a path inside the project, or one that starts with ~/ or $HOME/.", p)
		}
		return filepath.Clean(p), nil
	case !e.FromProject:
		return "", refuse(CodeRelative, p, "%s needs a full path or one that starts with ~/ or $HOME/. The user's defaults belong to no project.", p)
	case !filepath.IsLocal(p):
		return "", refuse(CodeOutside, p, "%s leaves the project. Use a path inside the project, or one that starts with ~/.", p)
	}
	return filepath.Join(projectFolder, p), nil
}

func cleanUnder(home, rest string, e Entry) (string, error) {
	if home == "" {
		return "", refuse(CodeVariable, e.Path, "%s needs a home folder, and this computer has none.", e.Path)
	}
	switch {
	case rest == "":
		return "", refuse(CodeNotASkill, e.Path, "%s has to be a folder of skills.", e.Path)
	case !filepath.IsLocal(rest):
		return "", refuse(CodeOutside, e.Path, "%s uses .. to leave your home folder. Write the full path instead.", e.Path)
	}
	return filepath.Join(home, rest), nil
}

// CheckForm checks what needs no disk: that the line can be expanded.
func CheckForm(e Entry, home, projectFolder string) error {
	_, err := Expand(e, home, projectFolder)
	return err
}

// Slug names the folder that holds a skill's folder, for people: Claude shows it when two
// skills have one name. "~/.agents/skills" is "agents-skills".
func Slug(container string) string {
	parts := strings.FieldsFunc(filepath.ToSlash(container), func(r rune) bool { return r == '/' })
	if len(parts) > 2 {
		parts = parts[len(parts)-2:]
	}
	var b strings.Builder
	for _, r := range strings.ToLower(strings.Join(parts, "-")) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "-"):
			b.WriteByte('-')
		}
	}
	slug := strings.Trim(b.String(), "-")
	if slug == "" {
		return "skills"
	}
	return slug
}

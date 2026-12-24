package session

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

const (
	maxNameLength = 80
	// maxNameBytes is for new names. Many disks allow 255 bytes for a folder, and Git
	// adds an ending of its own to the file of a branch.
	maxNameBytes = 200
)

// NameError says why a session cannot have a name, in a sentence for people.
type NameError struct{ Message string }

func (e *NameError) Error() string { return e.Message }

// What Git allows in no branch, or only in some places.
var notInBranch = regexp.MustCompile(`[~^:?*\[\]\\@{}"'<>|\s[:cntrl:]]|\.\.|^[-.]|\.$|\.lock$`)

// checkNewName is strict, because the name of a new session names its branch and worktree.
// Git has the last word, in worktree.Service.Plan.
func checkNewName(name string) error {
	switch {
	case strings.Contains(name, "/"):
		return &NameError{"Use a name without slashes."}
	case notInBranch.MatchString(name):
		return &NameError{"Git can't use that name. Try letters, numbers and hyphens."}
	case len(name) > maxNameBytes:
		return &NameError{"Use a shorter name."}
	}
	return checkRename(name)
}

// checkRename lets a person call a session anything afterward.
func checkRename(name string) error {
	switch {
	case name == "" || name != strings.TrimSpace(name):
		return &NameError{"Enter a name, without spaces around it."}
	case utf8.RuneCountInString(name) > maxNameLength:
		return &NameError{"Use a shorter name."}
	}
	return nil
}

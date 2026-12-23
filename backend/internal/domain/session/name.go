package session

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

const maxNameLength = 80

// NameError says why a session cannot have a name, in a sentence for people.
type NameError struct{ Message string }

func (e *NameError) Error() string { return e.Message }

// What Git allows in no branch, or only in some places.
var notInBranch = regexp.MustCompile(`[~^:?*\[\]\\@{}"'<>|\s[:cntrl:]]|\.\.|^[-.]|\.$|\.lock$`)

// checkNewName is strict, because the name of a new session is to name its branch.
func checkNewName(name string) error {
	switch {
	case strings.Contains(name, "/"):
		return &NameError{"Use a name without slashes."}
	case notInBranch.MatchString(name):
		return &NameError{"Git can't use that name. Try letters, numbers and hyphens."}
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

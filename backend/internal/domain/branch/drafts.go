package branch

import (
	"fmt"
	"path"
	"regexp"
	"strings"
)

var ticket = regexp.MustCompile(`(?i)^[a-z]+-\d+$`)

// prefixOf names a ticket first, such as "HAR-142: ". Any other branch name says no
// more than the subject.
func prefixOf(branch string) string {
	if ticket.MatchString(branch) {
		return strings.ToUpper(branch) + ": "
	}
	return ""
}

func describeFiles(files []FileChange) string {
	if len(files) == 1 {
		return "Update " + path.Base(files[0].Path)
	}
	return fmt.Sprintf("Update %d files", len(files))
}

func draftCommit(branch string, files []FileChange) Message {
	if len(files) == 0 {
		return Message{}
	}
	return Message{Subject: prefixOf(branch) + describeFiles(files)}
}

// draftSquash keeps the first commit's message, and lists the others. Uncommitted
// files add nothing: a fix usually keeps the message as it is.
func draftSquash(branch string, commits []Commit, files []FileChange) Message {
	if len(commits) == 0 {
		return draftCommit(branch, files)
	}
	first := commits[len(commits)-1]
	var others []string
	for i := len(commits) - 2; i >= 0; i-- {
		others = append(others, strings.TrimPrefix(commits[i].Subject, prefixOf(branch)))
	}
	list := ""
	switch len(others) {
	case 0:
	case 1:
		list = others[0]
	default:
		list = "- " + strings.Join(others, "\n- ")
	}
	return Message{Subject: first.Subject, Body: strings.TrimSpace(first.Body + "\n\n" + list)}
}

package skill

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// MaxAgentFiles is how many agent files one entry can have.
const MaxAgentFiles = 200

// ListedAgent is an agent file that a setting names, found on this computer, and to be mounted.
type ListedAgent struct {
	// Name is what the CLI calls it: the frontmatter's name.
	Name string
	// MountName is the name of the file that it is mounted as, without .md. It is Name unless
	// that cannot be a file's name.
	MountName string
	// Slug names the folder that it comes from, for people. Agents of one folder share it.
	Slug string
	// Container is the real folder that holds the file.
	Container string
	// File is the real agent file.
	File  string
	Entry Entry
	Meta  Meta
}

// AgentResult is what the entries of the agents setting came to.
type AgentResult struct {
	Listed  []ListedAgent
	Skipped []Skipped
}

// ResolveAgents finds the agent files that the entries name, in order. Each entry is a folder,
// whose .md files are the agents: nothing below it is searched. An entry that is refused is an
// error, and nothing is returned. An agent in a folder that Claude reads by itself, such as
// ~/.claude/agents, is not listed again.
func (r *Resolver) ResolveAgents(ctx context.Context, projectFolder string, entries []Entry) (AgentResult, error) {
	var out AgentResult
	var realLoaded []string
	for _, folder := range r.LoadedAgents(projectFolder) {
		if actual, _, err := r.disk.RealPath(folder); err == nil {
			realLoaded = append(realLoaded, actual)
		}
	}
	guards, err := r.guards(ctx)
	if err != nil {
		return AgentResult{}, err
	}
	slugs := map[string]string{} // container -> slug
	taken := map[string]bool{}   // slug -> in use
	seen := map[string]bool{}    // file -> listed
	for _, e := range entries {
		e.Agents = true
		container, missing, err := r.locate(ctx, projectFolder, e)
		if err != nil {
			return AgentResult{}, err
		}
		if missing != "" {
			out.Skipped = append(out.Skipped, Skipped{Entry: e, Problem: missing})
			continue
		}
		names, err := r.disk.Markdown(container)
		if err != nil {
			out.Skipped = append(out.Skipped, Skipped{Entry: e, Problem: container + " cannot be read: " + err.Error()})
			continue
		}
		if len(names) > MaxAgentFiles {
			out.Skipped = append(out.Skipped, Skipped{Entry: e, Problem: "this folder has more than 200 agent files, and only the first 200 are used"})
			names = names[:MaxAgentFiles]
		}
		slug, ok := slugs[container]
		if !ok {
			base := "agents-" + Slug(container)
			slug = base
			for n := 2; taken[slug]; n++ {
				slug = base + "-" + strconv.Itoa(n)
			}
			slugs[container], taken[slug] = slug, true
		}
		for _, name := range names {
			actual, _, err := r.disk.RealPath(filepath.Join(container, name))
			if err != nil {
				continue
			}
			// A link in the folder can lead anywhere, and is held to the same rules.
			if err := guards.refused(e, filepath.Dir(actual), actual != filepath.Join(container, name)); err != nil {
				return AgentResult{}, err
			}
			if seen[actual] || slices.ContainsFunc(realLoaded, func(l string) bool { return inside(actual, l) }) {
				continue
			}
			seen[actual] = true
			meta, err := r.disk.ReadMeta(actual)
			if err != nil {
				out.Skipped = append(out.Skipped, Skipped{Entry: e, Problem: name + " cannot be read: " + err.Error()})
				continue
			}
			if meta.Name == "" || meta.Description == "" {
				out.Skipped = append(out.Skipped, Skipped{Entry: e, Problem: name + " needs a name and a description in its frontmatter"})
				continue
			}
			mount, problem := agentMountName(meta.Name)
			if problem != "" {
				out.Skipped = append(out.Skipped, Skipped{Entry: e, Problem: name + " " + problem})
				continue
			}
			if i := slices.IndexFunc(out.Listed, func(l ListedAgent) bool { return l.Slug == slug && l.MountName == mount }); i >= 0 {
				out.Skipped = append(out.Skipped, Skipped{Entry: e, Problem: "also named " + meta.Name + " in " + out.Listed[i].File})
				continue
			}
			out.Listed = append(out.Listed, ListedAgent{
				Name: meta.Name, MountName: mount, Slug: slug, Container: container, File: actual, Entry: e, Meta: meta,
			})
		}
	}
	return out, nil
}

// Note is what a person should know about a line of the agents setting that works, or does
// not work fully: a folder that is not there, or a file that was skipped.
type Note struct {
	Entry       string
	FromProject bool
	Message     string
}

// AgentNotes says what is wrong with the agent files that the entries name, in sentences for
// people. A line that is refused has no notes: the settings say why. Nothing is mounted.
func (r *Resolver) AgentNotes(ctx context.Context, projectFolder string, entries []Entry) ([]Note, error) {
	found, err := r.ResolveAgents(ctx, projectFolder, entries)
	var refused *RefusedError
	if errors.As(err, &refused) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	notes := make([]Note, 0, len(found.Skipped))
	for _, s := range found.Skipped {
		message := sentence(s.Problem)
		if s.Problem == "not found" {
			message = "This folder was not found."
		}
		notes = append(notes, Note{Entry: s.Entry.Path, FromProject: s.Entry.FromProject, Message: message})
	}
	return notes, nil
}

func sentence(s string) string {
	if s == "" {
		return s
	}
	s = strings.ToUpper(s[:1]) + s[1:]
	if !strings.HasSuffix(s, ".") {
		s += "."
	}
	return s
}

// LoadedAgents are the folders of agents that Claude reads by itself.
func (r *Resolver) LoadedAgents(projectFolder string) []string {
	loaded := []string{filepath.Join(r.env.Home, ".claude", "agents")}
	if projectFolder != "" {
		loaded = append(loaded, filepath.Join(projectFolder, ".claude", "agents"))
	}
	return loaded
}

// agentMountName returns the name of the file, without .md, that an agent is mounted as.
func agentMountName(name string) (mount, problem string) {
	if mountNameOK.MatchString(name) {
		return name, ""
	}
	safe := strings.Trim(unsafeName.ReplaceAllString(name, "-"), "-.")
	if !mountNameOK.MatchString(safe) {
		return "", "has no name that can be mounted"
	}
	return safe, ""
}

// Package skillfiles reads skills from this computer: where a SKILL.md really is, what its
// frontmatter says, and which folders hold skills.
package skillfiles

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode"

	"go.yaml.in/yaml/v3"

	"github.com/cgund98/minke/backend/internal/domain/skill"
)

// headSize is how much of a SKILL.md is read. Frontmatter is short.
const headSize = 8 << 10

// countTime is how long a folder may be counted.
const countTime = 2 * time.Second

// Disk implements skill.Disk.
type Disk struct{}

var _ skill.Disk = Disk{}

// RealPath implements skill.Disk.
func (Disk) RealPath(path string) (string, bool, error) {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", false, err
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return "", false, err
	}
	return resolved, info.IsDir(), nil
}

// ReadMeta implements skill.Disk.
func (d Disk) ReadMeta(file string) (skill.Meta, error) {
	head, err := d.head(file, headSize)
	if err != nil {
		return skill.Meta{}, err
	}
	return ParseMeta(head), nil
}

// ReadText implements skill.Disk.
func (d Disk) ReadText(file string, limit int) (string, error) {
	head, err := d.head(file, limit)
	return string(head), err
}

// head reads the start of a file, and no other kind of file: a pipe would wait.
func (Disk) head(file string, limit int) ([]byte, error) {
	f, err := os.OpenFile(file, os.O_RDONLY|syscall.O_NONBLOCK, 0) //nolint:gosec // A skill that somebody named.
	if err != nil {
		return nil, err
	}
	defer f.Close() //nolint:errcheck // Nothing was written.
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("it is not a file")
	}
	return io.ReadAll(io.LimitReader(f, int64(limit)))
}

// ParseMeta reads the frontmatter at the start of a SKILL.md. What is wrong with it is a
// Problem of the result, and not an error: the skill may still work.
func ParseMeta(head []byte) skill.Meta {
	head = bytes.TrimPrefix(head, []byte("\xef\xbb\xbf"))
	text := strings.ReplaceAll(string(head), "\r\n", "\n")
	rest, ok := strings.CutPrefix(text, "---\n")
	if !ok {
		return skill.Meta{Problems: []string{"it has no frontmatter, so no description"}}
	}
	block, _, closed := strings.Cut(rest, "\n---")
	if !closed {
		return skill.Meta{Problems: []string{"its frontmatter does not end, or is longer than 8 KiB"}}
	}
	var raw map[string]any
	if err := yaml.Unmarshal([]byte(block), &raw); err != nil {
		return skill.Meta{Problems: []string{"its frontmatter cannot be read: " + firstLine(err.Error())}}
	}
	meta := skill.Meta{
		Name: text1(raw["name"]), Description: strings.TrimSpace(text1(raw["description"])), ArgumentHint: hint(raw["argument-hint"]),
		Hidden: raw["user-invocable"] == false, ModelOnly: raw["disable-model-invocation"] == true,
	}
	// Claude Code cannot start a skill whose name has spaces, since a name ends at the first one. It
	// lists such a skill by the name of its folder, and so does Minke.
	if strings.ContainsFunc(meta.Name, unicode.IsSpace) {
		meta.Problems = append(meta.Problems, "its name has spaces, so Claude calls it by the name of its folder")
		meta.Name = ""
	}
	if meta.Description == "" {
		meta.Problems = append(meta.Problems, "it has no description")
	}
	return meta
}

func text1(v any) string {
	if s, ok := v.(string); ok {
		return strings.TrimSpace(s)
	}
	return ""
}

// hint reads an argument hint. A person writes [issue-number] without quotes, which YAML
// takes for a list.
func hint(v any) string {
	list, ok := v.([]any)
	if !ok {
		return text1(v)
	}
	parts := make([]string, 0, len(list))
	for _, item := range list {
		parts = append(parts, fmt.Sprint(item))
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}

// Children implements skill.Disk.
func (Disk) Children(folder string) ([]string, error) {
	entries, err := os.ReadDir(folder)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var names []string
	for _, entry := range entries {
		info, err := os.Stat(filepath.Join(folder, entry.Name(), skill.FileName))
		if err == nil && info.Mode().IsRegular() {
			names = append(names, entry.Name())
		}
	}
	slices.Sort(names)
	return names, nil
}

// Markdown implements skill.Disk.
func (Disk) Markdown(folder string) ([]string, error) {
	entries, err := os.ReadDir(folder)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var names []string
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".md") || entry.Name() == skill.FileName {
			continue
		}
		if info, err := os.Stat(filepath.Join(folder, entry.Name())); err == nil && info.Mode().IsRegular() {
			names = append(names, entry.Name())
		}
	}
	slices.Sort(names)
	return names, nil
}

// Subfolders implements skill.Disk.
func (Disk) Subfolders(folder string) ([]string, error) {
	entries, err := os.ReadDir(folder)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var names []string
	for _, entry := range entries {
		if info, err := os.Stat(filepath.Join(folder, entry.Name())); err == nil && info.IsDir() {
			names = append(names, entry.Name())
		}
	}
	slices.Sort(names)
	return names, nil
}

// CountFiles implements skill.Disk.
func (Disk) CountFiles(folder string, limit int) (int, bool) {
	deadline := time.Now().Add(countTime)
	n := 0
	errStop := errors.New("enough")
	err := filepath.WalkDir(folder, func(_ string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return nil // What cannot be read is not counted.
		case time.Now().After(deadline):
			return errStop
		case !d.IsDir():
			if n++; n >= limit {
				return errStop
			}
		}
		return nil
	})
	return n, errors.Is(err, errStop)
}

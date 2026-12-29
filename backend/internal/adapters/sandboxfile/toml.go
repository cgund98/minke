package sandboxfile

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/pelletier/go-toml/v2"

	"github.com/cgund98/minke/backend/internal/domain/sandbox"
	sandboxconfig "github.com/cgund98/minke/backend/internal/domain/sandbox/config"
)

// document is the file.
type document struct {
	Image        *string           `toml:"image"`
	ImageArchive *string           `toml:"image_archive"`
	Runtime      *string           `toml:"runtime"`
	MemoryMB     *int              `toml:"memory_mb"`
	CPUs         *int              `toml:"cpus"`
	Setup        []string          `toml:"setup"`
	Copy         []string          `toml:"copy"`
	Caches       []string          `toml:"caches"`
	Env          map[string]string `toml:"env"`
	Skills       []string          `toml:"skills"`
	Agents       []string          `toml:"agents"`

	HostClaudePath *string `toml:"host_claude_path"`
}

// decode also returns the path of Claude's CLI with an error: sessions on this computer need
// nothing else of the file, and should not start another CLI because of a mistake in it.
func decode(content []byte) (sandboxconfig.Settings, error) {
	settings, err := decodeAll(content)
	if err != nil {
		settings.HostClaudePath = findHostClaudePath(string(content))
	}
	return settings, err
}

// findHostClaudePath looks at one line at a time, since the others cannot always be read.
func findHostClaudePath(content string) *string {
	for line := range strings.Lines(content) {
		if strings.HasPrefix(strings.TrimSpace(line), "[") {
			return nil // The rest belongs to a table.
		}
		var d struct {
			HostClaudePath *string `toml:"host_claude_path"`
		}
		if toml.Unmarshal([]byte(line), &d) == nil && d.HostClaudePath != nil {
			return d.HostClaudePath
		}
	}
	return nil
}

func decodeAll(content []byte) (sandboxconfig.Settings, error) {
	var d document
	err := toml.NewDecoder(bytes.NewReader(content)).DisallowUnknownFields().Decode(&d)
	var unknown *toml.StrictMissingError
	var wrong *toml.DecodeError
	switch {
	case errors.As(err, &unknown) && len(unknown.Errors) > 0:
		first := unknown.Errors[0]
		line, _ := first.Position()
		return sandboxconfig.Settings{}, invalid("line %d: there is no setting %q.", line, strings.Join(first.Key(), "."))
	case errors.As(err, &wrong):
		line, _ := wrong.Position()
		return sandboxconfig.Settings{}, invalid("line %d: %s.", line, strings.TrimPrefix(wrong.Error(), "toml: "))
	case err != nil:
		return sandboxconfig.Settings{}, invalid("%s.", strings.TrimPrefix(err.Error(), "toml: "))
	}
	return sandboxconfig.Settings{
		Image: d.Image, Runtime: (*sandbox.RuntimeName)(d.Runtime), MemoryMB: d.MemoryMB, CPUs: d.CPUs,
		ImageArchive: d.ImageArchive, Setup: d.Setup, Copy: d.Copy, Caches: d.Caches, Env: d.Env, Skills: d.Skills, Agents: d.Agents, HostClaudePath: d.HostClaudePath,
	}, nil
}

func invalid(format string, args ...any) error {
	return &sandboxconfig.InvalidError{Message: fmt.Sprintf(format, args...)}
}

// edit returns the content with new values. The file belongs to people, so it touches
// only the lines of values that differ: comments, order, and layout stay.
func edit(content []byte, before, after sandboxconfig.Settings) ([]byte, error) {
	pieces, err := split(string(content))
	if err != nil {
		return nil, err
	}
	for _, value := range []struct {
		key           string
		before, after any
	}{
		{"image", before.Image, after.Image},
		{"image_archive", before.ImageArchive, after.ImageArchive},
		{"runtime", before.Runtime, after.Runtime},
		{"memory_mb", before.MemoryMB, after.MemoryMB},
		{"cpus", before.CPUs, after.CPUs},
		{"setup", before.Setup, after.Setup},
		{"copy", before.Copy, after.Copy},
		{"caches", before.Caches, after.Caches},
		{"skills", before.Skills, after.Skills},
		{"agents", before.Agents, after.Agents},
		{sandboxconfig.SettingHostClaudePath, before.HostClaudePath, after.HostClaudePath},
	} {
		if sameValue(value.before, value.after) {
			continue
		}
		if pieces, err = set(pieces, "", value.key, value.after); err != nil {
			return nil, err
		}
	}
	if pieces, err = editEnv(pieces, before.Env, after.Env); err != nil {
		return nil, err
	}
	var text strings.Builder
	for _, p := range pieces {
		text.WriteString(p.text)
	}
	edited := []byte(text.String())
	// Whatever somebody has written there, the result has to say what was asked for.
	if got, err := decode(edited); err != nil || !sameSettings(got, after) {
		return nil, invalid("Minke cannot change this file. Edit it by hand.")
	}
	return edited, nil
}

func editEnv(pieces []piece, before, after map[string]string) ([]piece, error) {
	if maps.Equal(before, after) {
		return pieces, nil
	}
	// env = { … } or env.NAME = … at the top cannot be extended by a table.
	if slices.ContainsFunc(pieces, func(p piece) bool { return p.table == "" && p.key == "env" }) {
		pieces = slices.DeleteFunc(pieces, func(p piece) bool { return p.table == "" && p.key == "env" })
		before = nil
	}
	names := map[string]bool{}
	for _, all := range []map[string]string{before, after} {
		for name := range all {
			names[name] = true
		}
	}
	for _, name := range slices.Sorted(maps.Keys(names)) {
		old, had := before[name]
		value, has := after[name]
		if had == has && old == value {
			continue
		}
		var err error
		if !has {
			pieces, err = set(pieces, "env", name, nil)
		} else {
			pieces, err = set(pieces, "env", name, value)
		}
		if err != nil {
			return nil, err
		}
	}
	return pieces, nil
}

// piece is a part of the file: one key with its value, or a line without one.
type piece struct {
	table string // "" for the top.
	key   string // "" for the head of a table, a comment, or an empty line.
	text  string // With the line break.
}

// split takes a valid file apart. A value can have many lines: it ends where the text
// so far can be read.
func split(content string) ([]piece, error) {
	if content != "" && !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	lines := slices.Collect(strings.Lines(content))
	var pieces []piece
	table := ""
	for i := 0; i < len(lines); {
		start := strings.TrimSpace(lines[i])
		if start == "" || start[0] == '#' {
			pieces = append(pieces, piece{table: table, text: lines[i]})
			i++
			continue
		}
		key, text, err := firstExpression(lines[i:])
		if err != nil {
			return nil, err
		}
		if start[0] == '[' {
			table, key = key, ""
		}
		pieces = append(pieces, piece{table: table, key: key, text: text})
		i += strings.Count(text, "\n")
	}
	return pieces, nil
}

func firstExpression(lines []string) (key, text string, err error) {
	for _, line := range lines {
		text += line
		var value map[string]any
		if toml.Unmarshal([]byte(text), &value) == nil {
			for key = range value {
				return key, text, nil
			}
		}
	}
	return "", "", invalid("Minke cannot change this file. Edit it by hand.")
}

// set replaces the value of a key, adds it, or with nil takes it out.
func set(pieces []piece, table, key string, value any) ([]piece, error) {
	is := func(p piece) bool { return p.table == table && p.key == key }
	if isNil(value) {
		return slices.DeleteFunc(pieces, is), nil
	}
	text, err := toml.Marshal(map[string]any{key: value})
	if err != nil {
		return nil, err
	}
	added := piece{table: table, key: key, text: string(text)}
	if i := slices.IndexFunc(pieces, is); i >= 0 {
		pieces[i] = added
		return pieces, nil
	}
	// After the last value of its table, or else after the table's head.
	at := -1
	for i, p := range pieces {
		if p.table == table && (p.key != "" || strings.HasPrefix(strings.TrimSpace(p.text), "[")) {
			at = i + 1
		}
	}
	if at < 0 && table != "" {
		if len(pieces) > 0 {
			pieces = append(pieces, piece{table: table, text: "\n"})
		}
		return append(pieces, piece{table: table, text: "[" + table + "]\n"}, added), nil
	}
	if at < 0 { // A file without values at the top: before the first table.
		at = slices.IndexFunc(pieces, func(p piece) bool { return p.table != "" })
		if at < 0 {
			at = len(pieces)
		}
	}
	return slices.Insert(pieces, at, added), nil
}

func isNil(value any) bool {
	if value == nil {
		return true
	}
	v := reflect.ValueOf(value)
	return (v.Kind() == reflect.Pointer || v.Kind() == reflect.Slice) && v.IsNil()
}

// sameValue takes an empty list for a missing one.
func sameValue(a, b any) bool {
	if x, ok := a.([]string); ok {
		return slices.Equal(x, b.([]string))
	}
	return reflect.DeepEqual(a, b)
}

func sameSettings(a, b sandboxconfig.Settings) bool {
	return sameValue(a.Image, b.Image) && sameValue(a.ImageArchive, b.ImageArchive) && sameValue(a.Runtime, b.Runtime) && sameValue(a.MemoryMB, b.MemoryMB) &&
		sameValue(a.CPUs, b.CPUs) && slices.Equal(a.Setup, b.Setup) && slices.Equal(a.Copy, b.Copy) &&
		slices.Equal(a.Caches, b.Caches) && slices.Equal(a.Skills, b.Skills) && slices.Equal(a.Agents, b.Agents) && maps.Equal(a.Env, b.Env) && sameValue(a.HostClaudePath, b.HostClaudePath)
}

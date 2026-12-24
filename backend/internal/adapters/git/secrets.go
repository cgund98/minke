package git

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	// userInAddress finds user and password in any address, also inside of a command.
	userInAddress = regexp.MustCompile(`://([^\s/"']+)@`)
	// tokenAsUser finds a token in the place of a user's name, where GitHub and others take
	// one. Real names, such as alice@bitbucket.org, are shorter.
	tokenAsUser = regexp.MustCompile(`^(gh[a-z]_|github_pat_|glpat-|.{30,})`)
	// secretName are settings that hold nothing else.
	secretName = regexp.MustCompile(`(extraheader|token|password|smtppass|secret)$`)
	// passwordInHelper is one that a credential helper prints, and not a variable.
	passwordInHelper = regexp.MustCompile(`password=["']?[^\s"'$` + "`" + `;}]`)
)

// CheckNoSecrets refuses a repository whose settings hold a password or token: a sandbox
// sees all of .git, with the settings of its submodules and worktrees. It names the
// setting, and never the value. The user's own settings are elsewhere.
func (Worktrees) CheckNoSecrets(ctx context.Context, repository string) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	out, err := run(ctx, repository, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return refused(err)
	}
	folder := strings.TrimSuffix(out, "\n")
	var files []string
	err = filepath.WalkDir(folder, func(path string, entry fs.DirEntry, err error) error {
		switch {
		case errors.Is(err, fs.ErrNotExist): // Git has just removed it.
			return nil
		case err != nil:
			return err
		case !entry.IsDir() && (entry.Name() == "config" || entry.Name() == "config.worktree"):
			files = append(files, path)
		case entry.IsDir() && (entry.Name() == "objects" || entry.Name() == "refs" || entry.Name() == "logs"):
			return filepath.SkipDir
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("look for passwords in the settings of the repository: %w", err)
	}
	seen := map[string]bool{}
	for len(files) > 0 {
		file := files[0]
		files = files[1:]
		if seen[file] || !exists(file) {
			continue
		}
		seen[file] = true
		included, err := checkSettings(ctx, folder, file)
		if err != nil {
			return err
		}
		files = append(files, included...)
	}
	return nil
}

// checkSettings checks one file, and returns those that it includes from the same folder.
func checkSettings(ctx context.Context, folder, file string) (included []string, err error) {
	out, err := run(ctx, folder, "config", "--file", file, "--no-includes", "--list", "-z")
	if err != nil {
		return nil, refused(err)
	}
	for setting := range strings.SplitSeq(out, "\x00") {
		name, value, _ := strings.Cut(setting, "\n")
		first, last := strings.IndexByte(name, '.'), strings.LastIndexByte(name, '.')
		if first < 0 {
			continue
		}
		section, middle, key := name[:first], "", name[last+1:]
		if last > first {
			middle = name[first+1 : last]
		}
		if (section == "include" || section == "includeif") && key == "path" {
			if !filepath.IsAbs(value) {
				value = filepath.Join(filepath.Dir(file), value)
			}
			if inside, err := filepath.Rel(folder, value); err == nil && filepath.IsLocal(inside) {
				included = append(included, value)
			}
			continue
		}
		inHelper := key == "helper" && strings.HasPrefix(value, "!") && passwordInHelper.MatchString(value)
		inMiddle := holdsSecret(middle)
		if !inMiddle && !inHelper && !holdsSecret(value) && (value == "" || !secretName.MatchString(key)) {
			continue
		}
		if inMiddle {
			name = section + ".<address>." + key
		}
		where, err := filepath.Rel(folder, file)
		if err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("the Git setting %s of this repository, in .git/%s, holds a password or token, which everything in the sandbox could read. "+
			"Take it out, such as with a credential helper, and try again", name, where)
	}
	return included, nil
}

func holdsSecret(text string) bool {
	for _, found := range userInAddress.FindAllStringSubmatch(text, -1) {
		user, password, _ := strings.Cut(found[1], ":")
		if password != "" || tokenAsUser.MatchString(user) {
			return true
		}
	}
	return false
}

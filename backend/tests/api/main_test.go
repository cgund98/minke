// Package api tests minke-api from the outside: each test starts the real
// binary as the Tauri shell does, and talks to it over HTTP. It may import
// api/v1 for the public types, and nothing from internal/.
//
// The guide is docs/guides/testing.md.
package api

import (
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
)

const moduleRoot = "../.."

// binary is the minke-api that TestMain built.
var binary string

func TestMain(m *testing.M) {
	if os.Getenv(fakeGHVariable) != "" && len(os.Args) > 1 && (os.Args[1] == "api" || os.Args[1] == "auth") {
		runFakeGH()
		return
	}
	if os.Getenv(fakeClaudeVariable) != "" {
		runFakeClaude()
		return
	}
	os.Exit(run(m))
}

func run(m *testing.M) int {
	dir, err := os.MkdirTemp("", "minke-api-test-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer func() { _ = os.RemoveAll(dir) }()

	// The race detector makes the process exit with an error after a race, which
	// fails the clean exit every test ends with.
	binary = filepath.Join(dir, "minke-api")
	build := exec.Command("go", "build", "-race", "-o", binary, "./cmd/minke-api")
	build.Dir = moduleRoot
	if out, err := build.CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "build minke-api: %v\n%s", err, out)
		return 1
	}
	return m.Run()
}

// dependOnSources looks at every file of the module. Go reuses a test result
// until something the test itself touched has changed, and it cannot see what
// the build above reads. Without this, a broken API passes from the cache.
//
// Go notes files only once the tests run, so startServer calls this, not
// TestMain.
var dependOnSources = sync.OnceValue(func() error {
	return filepath.WalkDir(moduleRoot, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if name := entry.Name(); name == "bin" || name == "tmp" {
				return fs.SkipDir
			}
			return nil
		}
		_, err = os.Stat(path)
		return err
	})
})

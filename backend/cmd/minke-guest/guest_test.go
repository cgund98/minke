package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseStat(t *testing.T) {
	const rest = " 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 4711 0 0"
	p, err := parseStat("12 (a) (b c) S 3 7 7" + rest)
	require.NoError(t, err)
	assert.Equal(t, process{pid: 12, parent: 3, group: 7, started: "4711"}, p)
	p, err = parseStat("12 (bash) S 3 7 7 34816" + rest[2:])
	require.NoError(t, err)
	assert.True(t, p.hasTerminal)
	assert.True(t, p.runsCommand())
	p, err = parseStat("12 (bash) S 3 7 7 34816 7" + rest[4:])
	require.NoError(t, err)
	assert.False(t, p.runsCommand())
	_, err = parseStat("12 (sh) Z 3 7 7" + rest)
	require.ErrorIs(t, err, errEnded)
	_, err = parseStat("12 (sh")
	require.Error(t, err)
}

func TestBelongingFindsWhatAProgramStarted(t *testing.T) {
	all := []process{
		{pid: 1, group: 1},
		{pid: 10, group: 10, started: "a", mark: "x"},
		{pid: 11, parent: 10, group: 10, started: "b"}, // Dropped the variable.
		{pid: 12, parent: 1, group: 10, started: "c"},  // Its parent has ended.
		{pid: 13, parent: 11, group: 13, started: "d"}, // Left the group.
		{pid: 20, group: 20, started: "e", mark: "y"},
	}
	pids := func(found []process) (all []int) {
		for _, p := range found {
			all = append(all, p.pid)
		}
		return all
	}
	known := map[string]bool{}
	assert.Equal(t, []int{10, 11, 12, 13}, pids(belonging(all, "x", known)))
	assert.Equal(t, []int{13}, pids(belonging([]process{{pid: 13, parent: 1, group: 13, started: "d"}, all[5]}, "x", known)),
		"also once nothing leads to it any more")
	assert.Empty(t, belonging([]process{{pid: 13, parent: 1, group: 13, started: "later"}}, "x", known), "another process with its number")
	assert.Equal(t, []int{10, 11, 12, 13, 20}, pids(belonging(all, "", known)))
}

func TestProgramItself(t *testing.T) {
	all := []process{{pid: 1}, {pid: 12, parent: 10, mark: "x"}, {pid: 9, mark: "y"}, {pid: 10, mark: "x"}, {pid: 13, parent: 1, mark: "x"}}
	p, found := programItself(all, "x")
	assert.True(t, found)
	assert.Equal(t, 10, p.pid, "not what it started")
	_, found = programItself(all, "z")
	assert.False(t, found)
	_, found = programItself(all, "")
	assert.False(t, found)
}

// In a VM, everything has a parent with a number. An orphan's is the first process.
func TestProgramItselfInAVM(t *testing.T) {
	all := []process{
		{pid: 1}, {pid: 13, parent: 1, mark: "x"}, {pid: 12, parent: 10, mark: "x"}, {pid: 9, parent: 1, keeps: true}, {pid: 10, parent: 9, mark: "x"},
	}
	p, found := programItself(all, "x")
	assert.True(t, found)
	assert.Equal(t, 10, p.pid)
	assert.True(t, isKeep([]byte("/run/minke/minke-guest\x00keep\x00501\x00")))
	for _, other := range []string{"", "minke-guest\x00run\x00x\x00", "sh\x00keep\x00x\x00"} {
		assert.False(t, isKeep([]byte(other)), other)
	}
}

func TestPrepare(t *testing.T) {
	folder := t.TempDir()
	passwd, home := filepath.Join(folder, "passwd"), filepath.Join(folder, "home")
	require.NoError(t, os.WriteFile(passwd, []byte("root:x:0:0:root:/root:/bin/sh"), 0o600))
	require.NoError(t, os.MkdirAll(filepath.Join(home, ".cache/pnpm"), 0o700))
	for range 2 {
		require.NoError(t, prepare(passwd, os.Getuid(), os.Getgid(), home, []string{filepath.Join(home, ".cache/pnpm")}))
	}
	content, err := os.ReadFile(passwd) //nolint:gosec // The test's own.
	require.NoError(t, err)
	if os.Getuid() != 0 {
		assert.Regexp(t, `^root:.*\nminke:x:\d+:\d+::.*home:/bin/sh\n$`, string(content), "once")
	}
	require.Error(t, prepare(passwd, os.Getuid(), os.Getgid(), home, []string{folder}))

	missing := filepath.Join(folder, "deep/home")
	require.NoError(t, prepare(passwd, os.Getuid(), os.Getgid(), missing, nil))
	assert.DirExists(t, missing, "as in a new VM")

	require.NoError(t, os.Symlink(folder, filepath.Join(home, "link")))
	require.Error(t, prepare(passwd, os.Getuid(), os.Getgid(), home, []string{filepath.Join(home, "link/passwd")}))
}

func TestReadToken(t *testing.T) {
	path := filepath.Join(t.TempDir(), "token")
	token, err := readToken(path)
	require.NoError(t, err)
	assert.Empty(t, token)
	require.NoError(t, os.WriteFile(path, []byte("abc\n"), 0o600))
	token, err = readToken(path)
	require.NoError(t, err)
	assert.Equal(t, "abc", token)
	for _, content := range []string{"", "\n", "secret one"} {
		require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
		_, err = readToken(path)
		require.Error(t, err)
		assert.NotContains(t, err.Error(), "secret")
	}
}

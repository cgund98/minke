package main

import (
	"bufio"
	"bytes"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/internal/adapters/guest/programoutput"
)

func TestParseUser(t *testing.T) {
	user, err := parseUser("Name:\tnode\nUid:\t501\t0\t0\t0\nGid:\t20\t20\t20\t20\n")
	require.NoError(t, err)
	assert.Equal(t, 501, user, "the real one")
	_, err = parseUser("Name:\tnode\n")
	require.Error(t, err)
}

// What another user's process has started is found, but only the own ones can be ended.
func TestOnlyTheUsersProcessesCount(t *testing.T) {
	all := []process{
		{pid: 2, user: 0, started: "a"},
		{pid: 10, user: 501, started: "b", mark: "x"},
		{pid: 11, parent: 10, user: 0, started: "c"},
		{pid: 12, parent: 11, user: 501, started: "d"},
		{pid: 20, user: 999, started: "e"},
	}
	pids := func(found []process) (all []int) {
		for _, p := range found {
			all = append(all, p.pid)
		}
		return all
	}
	assert.Equal(t, []int{10, 12}, pids(ofUser(belonging(all, "x", map[string]bool{}), 501)))
	assert.Equal(t, []int{10, 12}, pids(ofUser(belonging(all, "", map[string]bool{}), 501)))
}

func TestHoldUntilInputEnds(t *testing.T) {
	t.Cleanup(func() { signal.Reset() })
	bootFile := filepath.Join(t.TempDir(), "boot_id")
	require.NoError(t, os.WriteFile(bootFile, []byte("this-boot\n"), 0o600))
	input, open := io.Pipe()
	printed, output := io.Pipe()
	done := make(chan error, 1)
	go func() { done <- holdUntilInputEnds(input, output, bootFile) }()
	line, err := bufio.NewReader(printed).ReadString('\n')
	require.NoError(t, err)
	assert.Equal(t, "this-boot\n", line)
	_, err = open.Write([]byte("something"))
	require.NoError(t, err)
	select {
	case err := <-done:
		t.Fatal("it ended while its input was open", err)
	default:
	}
	require.NoError(t, open.Close())
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("it did not end")
	}
}

func TestCheckBoot(t *testing.T) {
	path := filepath.Join(t.TempDir(), "boot_id")
	require.NoError(t, checkBoot("", path), "it is not asked for")
	require.Error(t, checkBoot("one", path), "nobody knows")
	require.NoError(t, os.WriteFile(path, []byte("one\n"), 0o600))
	require.NoError(t, checkBoot("one", path))
	require.ErrorIs(t, checkBoot("two", path), errOtherBoot)
}

func TestMemoryUsed(t *testing.T) {
	used, err := memoryUsed("MemTotal:        4000 kB\nMemFree:          100 kB\nMemAvailable:    3000 kB\nHugePages_Total:       0\n")
	require.NoError(t, err)
	assert.Equal(t, int64(1000<<10), used)
	for _, table := range []string{"", "MemTotal: 4000 kB\n", "MemTotal: many kB\nMemAvailable: 1 kB\n"} {
		_, err = memoryUsed(table)
		require.Error(t, err)
	}
}

// What keep itself does not want to hear must still reach the program.
func TestAKeptProgramCanBeAskedToEnd(t *testing.T) {
	t.Cleanup(func() { signal.Reset() })
	own := os.Stdin // Which keep closes.
	t.Cleanup(func() { os.Stdin = own })
	for _, name := range []string{"TERM", "INT", "HUP", "PIPE"} {
		var err error
		os.Stdin, err = os.Open(os.DevNull)
		require.NoError(t, err)
		var out bytes.Buffer
		require.NoError(t, keep(keptProgram{mark: "mark", args: []string{"/bin/sh", "-c", "kill -" + name + " $$; exit 7"}}, &out))
		frames := programoutput.NewReader(&out)
		code := -1
		for {
			kind, data, err := frames.Next()
			if err != nil {
				break
			}
			if kind == programoutput.Ended {
				code, err = programoutput.ExitCode(data)
				require.NoError(t, err)
			}
		}
		assert.Greater(t, code, 128, name)
	}
}

func TestParseKeep(t *testing.T) {
	kept, err := parseKeep([]string{"501", "20", "p1", "echo", "hi"})
	require.NoError(t, err)
	assert.Equal(t, &syscall.Credential{Uid: 501, Gid: 20, Groups: []uint32{20}}, kept.user)
	assert.Equal(t, "p1", kept.mark)
	assert.Equal(t, []string{"echo", "hi"}, kept.args)
	assert.Nil(t, kept.size)
	kept, err = parseKeep([]string{"--terminal=101x31", "501", "20", "p1", "echo"})
	require.NoError(t, err)
	assert.Equal(t, &terminalSize{columns: 101, rows: 31}, kept.size)
	assert.Equal(t, []string{"echo"}, kept.args)
	for _, args := range [][]string{{"501", "20", "p1"}, {"x", "20", "p1", "echo"}, {"0", "0", "p1", "echo"}, {"--terminal=80", "501", "20", "p1", "echo"}, {"--terminal=80x24x1", "501", "20", "p1", "echo"}} {
		_, err := parseKeep(args)
		require.Error(t, err, args)
	}
}

func TestMemoryKills(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vmstat")
	assert.Zero(t, memoryKills(path))
	require.NoError(t, os.WriteFile(path, []byte("nr_free_pages 5\noom_kill 3\noom_kill_x 9\n"), 0o600))
	assert.Equal(t, 3, memoryKills(path))
}

func TestStopDockerWithoutOne(t *testing.T) {
	path := filepath.Join(t.TempDir(), "docker.pid")
	require.NoError(t, stopDocker(path, time.Second))
	for _, content := range []string{"", "1\n", "-1\n"} { // Never everything.
		require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
		require.Error(t, stopDocker(path, time.Second), content)
	}
}

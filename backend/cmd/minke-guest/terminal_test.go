package main

import (
	"errors"
	"io"
	"os"
	"os/signal"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/internal/adapters/guest/programoutput"
	"github.com/cgund98/minke/backend/internal/adapters/programterminal"
)

func TestAKeptProgramHasATerminal(t *testing.T) {
	t.Cleanup(func() { signal.Reset() })
	own := os.Stdin
	t.Cleanup(func() { os.Stdin = own })
	input, typed, err := os.Pipe()
	require.NoError(t, err)
	defer typed.Close() //nolint:errcheck // The test's own.
	os.Stdin = input
	reported, out := io.Pipe()
	done := make(chan error, 1)
	go func() {
		err := keep(keptProgram{mark: "m", size: &terminalSize{columns: 101, rows: 31}, args: []string{"/bin/sh", "-c", "stty size; read line; echo \"<$line>\"; exit 3"}}, out)
		done <- errors.Join(err, out.Close())
	}()
	_, err = io.WriteString(typed, "hello\n")
	require.NoError(t, err)
	frames := programoutput.NewReader(reported)
	var printed strings.Builder
	code := -1
	for {
		kind, data, err := frames.Next()
		if err != nil {
			break
		}
		switch kind {
		case programoutput.Stdout:
			printed.Write(data)
		case programoutput.Ended:
			code, err = programoutput.ExitCode(data)
			require.NoError(t, err)
		}
	}
	require.NoError(t, <-done)
	assert.Contains(t, printed.String(), "31 101\r\n")
	assert.Contains(t, printed.String(), "<hello>")
	assert.Equal(t, 3, code)
}

// stuckTerminal reads nothing until it is let go.
type stuckTerminal struct {
	begun, letGo chan struct{}
	typed        chan string
}

func (s stuckTerminal) Write(data []byte) (int, error) {
	s.typed <- string(data)
	if string(data) == "paste" {
		close(s.begun)
		<-s.letGo
		return 0, programterminal.ErrNotRead
	}
	return len(data), nil
}

func TestWhatWaitsIsTypedAtOnce(t *testing.T) {
	terminal := stuckTerminal{begun: make(chan struct{}), letGo: make(chan struct{}), typed: make(chan string, 9)}
	from, input := io.Pipe()
	notRead := make(chan struct{}, 9)
	done := make(chan struct{})
	go func() { typeInto(terminal, from, func() { notRead <- struct{}{} }); close(done) }()
	for _, text := range []string{"paste", "more", "\x03"} {
		_, err := io.WriteString(input, text)
		require.NoError(t, err)
		if text == "paste" {
			<-terminal.begun
		}
	}
	require.NoError(t, input.Close()) // It has been read by now, up to the last piece.
	close(terminal.letGo)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("it did not end with its input")
	}
	close(terminal.typed)
	var all []string
	for text := range terminal.typed {
		all = append(all, text)
	}
	assert.Equal(t, "paste", all[0])
	assert.Equal(t, "more\x03", strings.Join(all[1:], ""))
	assert.Len(t, notRead, 1)
}

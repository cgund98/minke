package programoutput

import (
	"bytes"
	"io"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFrames(t *testing.T) {
	var stream bytes.Buffer
	w := NewWriter(&stream)
	require.NoError(t, w.Write(Started, nil))
	require.NoError(t, w.Write(Stdout, bytes.Repeat([]byte("x"), MaxData+1)))
	require.NoError(t, w.Write(Stderr, []byte("no\n")))
	require.NoError(t, w.WriteEnd(137))
	r := NewReader(&stream)
	for _, want := range []struct {
		kind   Kind
		length int
	}{{Started, 0}, {Stdout, MaxData}, {Stdout, 1}, {Stderr, 3}, {Ended, 3}} {
		kind, data, err := r.Next()
		require.NoError(t, err)
		assert.Equal(t, want.kind, kind)
		assert.Len(t, data, want.length)
		if kind == Ended {
			code, err := ExitCode(data)
			require.NoError(t, err)
			assert.Equal(t, 137, code)
		}
	}
	_, _, err := r.Next()
	require.ErrorIs(t, err, io.EOF)
}

func TestFramesFromSomethingElse(t *testing.T) {
	for name, stream := range map[string]string{
		"no kind":       "hello, this is a shell",
		"too long":      "\x02\xff\xff\xff\xff",
		"a part":        "\x02\x00\x00\x00\x09abc",
		"half a header": "\x02\x00",
	} {
		_, _, err := NewReader(bytes.NewBufferString(stream)).Next()
		require.Error(t, err, name)
		require.NotErrorIs(t, err, io.EOF, name)
	}
	for _, code := range []string{"", "-1", "256", "x"} {
		_, err := ExitCode([]byte(code))
		require.Error(t, err, code)
	}
}

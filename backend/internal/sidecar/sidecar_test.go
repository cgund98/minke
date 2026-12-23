package sidecar

import (
	"bytes"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const token = "0123456789abcdef0123456789abcdef"

func TestReadToken(t *testing.T) {
	tests := map[string]struct {
		input   string
		wantErr bool
	}{
		"valid":       {input: `{"token":"` + token + `"}` + "\n"},
		"short token": {input: `{"token":"abc"}` + "\n", wantErr: true},
		"no token":    {input: "{}\n", wantErr: true},
		"not JSON":    {input: token + "\n", wantErr: true},
		"closed":      {input: "", wantErr: true},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			got, err := NewConn(strings.NewReader(tt.input), nil).ReadToken()
			if tt.wantErr {
				require.Error(t, err)
				require.NotContains(t, err.Error(), token)
				return
			}
			require.NoError(t, err)
			require.Equal(t, token, got)
		})
	}
}

func TestReadyIsOneLine(t *testing.T) {
	var out bytes.Buffer
	require.NoError(t, NewConn(nil, &out).Ready("127.0.0.1:5000", "1.2.3"))

	// Compared as text, not as JSON: the shell reads exactly one line.
	want := `{"event":"ready","addr":"127.0.0.1:5000","version":"1.2.3"}` + "\n"
	require.Equal(t, want, out.String())
}

func TestWaitForShutdown(t *testing.T) {
	tests := map[string]struct{ input, want string }{
		"event":                 {`{"event":"shutdown"}` + "\n", "shutdown requested"},
		"unknown lines ignored": {"what\n{\"event\":\"other\"}\n{\"event\":\"shutdown\"}\n", "shutdown requested"},
		"shell gone":            {"", "stdin closed"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, tt.want, NewConn(strings.NewReader(tt.input), nil).WaitForShutdown())
		})
	}
}

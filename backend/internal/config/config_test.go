package config

import (
	"io"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParse(t *testing.T) {
	tests := map[string]struct {
		args    []string
		want    Config
		wantErr bool
	}{
		"sidecar": {
			args: []string{"--allow-origin", "tauri://localhost", "--log-file", "/tmp/api.log"},
			want: Config{Addr: "127.0.0.1:0", AllowedOrigins: []string{"tauri://localhost"}, LogFile: "/tmp/api.log"},
		},
		"dev": {
			args: []string{"--dev"},
			want: Config{Dev: true, Addr: DevAddr, AllowedOrigins: []string{DevOrigin}},
		},
		"dev elsewhere": {
			args: []string{"--dev", "--addr", "127.0.0.1:5000", "--allow-origin", "http://127.0.0.1:5001"},
			want: Config{Dev: true, Addr: "127.0.0.1:5000", AllowedOrigins: []string{"http://127.0.0.1:5001"}},
		},
		"any origin":     {args: []string{"--allow-origin", "*"}, wantErr: true},
		"all interfaces": {args: []string{"--addr", "0.0.0.0:5000"}, wantErr: true},
		"no host":        {args: []string{"--addr", ":5000"}, wantErr: true},
		"no port":        {args: []string{"--addr", "127.0.0.1"}, wantErr: true},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			got, err := Parse(tt.args, io.Discard)
			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.want, got)
		})
	}
}

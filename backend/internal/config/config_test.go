package config

import (
	"io"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParse(t *testing.T) {
	defaults := func(c Config) Config {
		c.AppPath, c.DBSubpath, c.ClaudeCommand, c.GHCommand = "/minke", "db", "claude", "gh"
		return c
	}
	tests := map[string]struct {
		args    []string
		env     map[string]string
		want    Config
		wantErr bool
	}{
		"sidecar": {
			args: []string{"--allow-origin", "tauri://localhost", "--log-file", "/tmp/api.log"},
			want: defaults(Config{Addr: "127.0.0.1:0", AllowedOrigins: []string{"tauri://localhost"}, LogFile: "/tmp/api.log"}),
		},
		"dev": {
			args: []string{"--dev"},
			want: defaults(Config{Dev: true, Addr: DevAddr, AllowedOrigins: []string{DevOrigin}}),
		},
		"dev elsewhere": {
			args: []string{"--dev", "--addr", "127.0.0.1:5000", "--allow-origin", "http://127.0.0.1:5001"},
			want: defaults(Config{Dev: true, Addr: "127.0.0.1:5000", AllowedOrigins: []string{"http://127.0.0.1:5001"}}),
		},
		"any origin":     {args: []string{"--allow-origin", "*"}, wantErr: true},
		"all interfaces": {args: []string{"--addr", "0.0.0.0:5000"}, wantErr: true},
		"no host":        {args: []string{"--addr", ":5000"}, wantErr: true},
		"no port":        {args: []string{"--addr", "127.0.0.1"}, wantErr: true},
		"paths from the environment": {
			env:  map[string]string{"MINKE_APP_PATH": "/dev/../app", "MINKE_DB_SUBPATH": "data/db", "MINKE_CLAUDE_COMMAND": "/bin/claude", "MINKE_GH_COMMAND": "/bin/gh"},
			want: Config{Addr: "127.0.0.1:0", AppPath: "/app", DBSubpath: "data/db", ClaudeCommand: "/bin/claude", GHCommand: "/bin/gh"},
		},
		"a flag beats the environment": {
			args: []string{"--app-path", "/flag", "--db-subpath", "store"},
			env:  map[string]string{"MINKE_APP_PATH": "/env", "MINKE_DB_SUBPATH": "env"},
			want: Config{Addr: "127.0.0.1:0", AppPath: "/flag", DBSubpath: "store", ClaudeCommand: "claude", GHCommand: "gh"},
		},
		"a file with Claude's token": {
			env:  map[string]string{"MINKE_APP_PATH": "/minke", "MINKE_CLAUDE_TOKEN_FILE": "/home/claude-token"},
			want: defaults(Config{Addr: "127.0.0.1:0", ClaudeTokenFile: "/home/claude-token"}),
		},
		"the usual file with Claude's token": {
			env:  map[string]string{"MINKE_APP_PATH": "/minke", "HOME": "/home/me"},
			want: defaults(Config{Addr: "127.0.0.1:0", ClaudeTokenFile: "/home/me/.minke/secrets/claude-token", ClaudeTokenIsDefault: true, MicrosandboxHome: "/home/me/.minke/microsandbox"}),
		},
		"other places than usual": {
			env:  map[string]string{"MINKE_APP_PATH": "/minke", "HOME": "/home/me", "MINKE_CLAUDE_TOKEN_FILE": "/other", "MINKE_MICROSANDBOX_HOME": "/vms"},
			want: defaults(Config{Addr: "127.0.0.1:0", ClaudeTokenFile: "/other", MicrosandboxHome: "/vms"}),
		},
		"no whole path for VMs":   {args: []string{"--microsandbox-home", "vms"}, wantErr: true},
		"the token itself":        {args: []string{"--claude-token-file", "sk-ant-made-up"}, wantErr: true},
		"no app path":             {env: map[string]string{"MINKE_APP_PATH": ""}, wantErr: true},
		"database outside of app": {args: []string{"--db-subpath", "../db"}, wantErr: true},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			env := tt.env
			if env == nil {
				env = map[string]string{"MINKE_APP_PATH": "/minke"}
			}
			got, err := Parse(tt.args, func(name string) string { return env[name] }, io.Discard)
			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.want, got)
			require.Equal(t, got.AppPath+"/"+got.DBSubpath, got.DBPath())
		})
	}
}

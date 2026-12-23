// Package config reads the command line of minke-api.
package config

import (
	"cmp"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"path/filepath"
)

const (
	// DevAddr is where the API listens with --dev. Vite proxies /api to it.
	DevAddr = "127.0.0.1:1441"
	// DevOrigin is the Vite dev server.
	DevOrigin = "http://localhost:1440"
	// sidecarAddr asks the system for a free port.
	sidecarAddr = "127.0.0.1:0"

	// The environment variables stand in for a flag that is not given.
	appPathVariable       = "MINKE_APP_PATH"
	dbSubpathVariable     = "MINKE_DB_SUBPATH"
	claudeCommandVariable = "MINKE_CLAUDE_COMMAND"

	defaultDBSubpath     = "db"
	defaultClaudeCommand = "claude"
)

// Config holds the settings the process starts with.
type Config struct {
	// Dev runs the API alone: a known port, no token, and no handshake.
	Dev bool
	// Addr is the loopback address to listen on.
	Addr string
	// AllowedOrigins are the page origins that may call the API.
	AllowedOrigins []string
	// LogFile receives a copy of the log. Empty means stderr only.
	LogFile string
	// AppPath is the absolute folder that holds everything Minke stores.
	AppPath string
	// DBSubpath is the database's folder, inside AppPath.
	DBSubpath string
	// ClaudeCommand is the name or path of Claude's CLI.
	ClaudeCommand string
}

// DBPath returns the folder that holds the database.
func (c Config) DBPath() string { return filepath.Join(c.AppPath, c.DBSubpath) }

// Parse reads the flags in args, without the program name. getenv supplies the
// environment, usually os.Getenv.
func Parse(args []string, getenv func(string) string, output io.Writer) (Config, error) {
	var cfg Config

	flags := flag.NewFlagSet("minke-api", flag.ContinueOnError)
	flags.SetOutput(output)
	flags.BoolVar(&cfg.Dev, "dev", false, "run alone, on "+DevAddr+" by default, without a token")
	flags.StringVar(&cfg.Addr, "addr", "", "loopback address to listen on, as 127.0.0.1:port")
	flags.StringVar(&cfg.LogFile, "log-file", "", "also write the log to this file")
	flags.StringVar(&cfg.AppPath, "app-path", getenv(appPathVariable),
		"folder that holds everything Minke stores (or "+appPathVariable+")")
	flags.StringVar(&cfg.DBSubpath, "db-subpath", cmp.Or(getenv(dbSubpathVariable), defaultDBSubpath),
		"the database's folder inside --app-path (or "+dbSubpathVariable+")")
	flags.StringVar(&cfg.ClaudeCommand, "claude-command", cmp.Or(getenv(claudeCommandVariable), defaultClaudeCommand),
		"name or path of Claude's CLI (or "+claudeCommandVariable+")")
	flags.Func("allow-origin", "page origin that may call the API (repeatable)", func(origin string) error {
		if origin == "" || origin == "*" {
			return errors.New("must be one exact origin")
		}
		cfg.AllowedOrigins = append(cfg.AllowedOrigins, origin)
		return nil
	})
	if err := flags.Parse(args); err != nil {
		return Config{}, err
	}

	if cfg.Addr == "" {
		cfg.Addr = sidecarAddr
		if cfg.Dev {
			cfg.Addr = DevAddr
		}
	}
	if host, _, err := net.SplitHostPort(cfg.Addr); err != nil || host != "127.0.0.1" {
		return Config{}, fmt.Errorf("--addr %q: must be 127.0.0.1:port", cfg.Addr)
	}
	if cfg.AppPath == "" {
		return Config{}, fmt.Errorf("--app-path or %s is required", appPathVariable)
	}
	var err error
	if cfg.AppPath, err = filepath.Abs(cfg.AppPath); err != nil {
		return Config{}, fmt.Errorf("--app-path: %w", err)
	}
	if !filepath.IsLocal(cfg.DBSubpath) {
		return Config{}, fmt.Errorf("--db-subpath %q: must stay inside --app-path", cfg.DBSubpath)
	}
	if cfg.Dev && len(cfg.AllowedOrigins) == 0 {
		cfg.AllowedOrigins = []string{DevOrigin}
	}
	return cfg, nil
}

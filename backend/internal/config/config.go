// Package config reads the command line of minke-api.
package config

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
)

const (
	// DevAddr is where the API listens with --dev. Vite proxies /api to it.
	DevAddr = "127.0.0.1:1441"
	// DevOrigin is the Vite dev server.
	DevOrigin = "http://localhost:1440"
	// sidecarAddr asks the system for a free port.
	sidecarAddr = "127.0.0.1:0"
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
}

// Parse reads the flags in args, without the program name.
func Parse(args []string, output io.Writer) (Config, error) {
	var cfg Config

	flags := flag.NewFlagSet("minke-api", flag.ContinueOnError)
	flags.SetOutput(output)
	flags.BoolVar(&cfg.Dev, "dev", false, "run alone, on "+DevAddr+" by default, without a token")
	flags.StringVar(&cfg.Addr, "addr", "", "loopback address to listen on, as 127.0.0.1:port")
	flags.StringVar(&cfg.LogFile, "log-file", "", "also write the log to this file")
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
	if cfg.Dev && len(cfg.AllowedOrigins) == 0 {
		cfg.AllowedOrigins = []string{DevOrigin}
	}
	return cfg, nil
}

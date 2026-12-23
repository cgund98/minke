// Package observability sets up logging and carries the logger in a context.
package observability

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
)

// maxLogBytes is the size at which the previous log is set aside at startup.
const maxLogBytes = 5 << 20

type loggerKey struct{}

// LoggerFromContext returns the request's logger, or the default one.
func LoggerFromContext(ctx context.Context) *slog.Logger {
	if logger, ok := ctx.Value(loggerKey{}).(*slog.Logger); ok {
		return logger
	}
	return slog.Default()
}

// SetLoggerOnContext returns a context that carries logger.
func SetLoggerOnContext(ctx context.Context, logger *slog.Logger) context.Context {
	return context.WithValue(ctx, loggerKey{}, logger)
}

// NewLogger writes to stderr and, when path is set, to that file too. Stdout is
// reserved for the handshake. The returned function closes the file.
func NewLogger(path string) (*slog.Logger, func() error, error) {
	if path == "" {
		return slog.New(slog.NewTextHandler(os.Stderr, nil)), func() error { return nil }, nil
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, nil, fmt.Errorf("create log folder: %w", err)
	}
	if info, err := os.Stat(path); err == nil && info.Size() > maxLogBytes {
		if err := os.Rename(path, path+".old"); err != nil {
			return nil, nil, fmt.Errorf("set aside the old log: %w", err)
		}
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, nil, fmt.Errorf("check log file: %w", err)
	}

	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, nil, fmt.Errorf("open log file: %w", err)
	}
	// The file comes first: MultiWriter stops at the first error, and stderr
	// breaks when the app that started this process is gone.
	return slog.New(slog.NewTextHandler(io.MultiWriter(file, os.Stderr), nil)), file.Close, nil
}

// Command minke-api is the local API behind the Minke window. The Tauri shell
// runs it as a sidecar; --dev runs it alone.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/cgund98/minke/backend/internal/bootstrap"
	"github.com/cgund98/minke/backend/internal/config"
	"github.com/cgund98/minke/backend/internal/observability"
	"github.com/cgund98/minke/backend/internal/presentation/httpapi"
	"github.com/cgund98/minke/backend/internal/sidecar"
)

// shutdownTimeout is shorter than the 10 seconds the shell waits before it
// kills this process.
const shutdownTimeout = 5 * time.Second

// version is set with -ldflags "-X main.version=…".
var version = "dev"

func main() {
	if err := run(); err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, "minke-api:", err)
		os.Exit(1)
	}
}

func run() (err error) {
	cfg, err := config.Parse(os.Args[1:], os.Getenv, os.Stderr)
	if err != nil {
		return err
	}
	logger, closeLog, err := observability.NewLogger(cfg.LogFile)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			logger.Error("stopped with an error", "error", err)
		}
		err = errors.Join(err, closeLog())
	}()

	// When the shell is gone, a write to stderr must fail instead of killing the
	// process before it has cleaned up.
	signal.Ignore(syscall.SIGPIPE)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var token string
	conn := sidecar.NewConn(os.Stdin, os.Stdout)
	if !cfg.Dev {
		if token, err = conn.ReadToken(); err != nil {
			return err
		}
	}

	app, err := bootstrap.NewApp(ctx, cfg, logger)
	if err != nil {
		return err
	}
	defer func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		err = errors.Join(err, app.Close(closeCtx))
	}()

	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", cfg.Addr)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	silent := newSilentConnections()
	server := &http.Server{
		Handler: bootstrap.NewRouter(httpapi.Options{
			Logger:         logger,
			Version:        version,
			Token:          token,
			AllowedOrigins: cfg.AllowedOrigins,
		}, app.Services),
		// Long requests, such as event streams, end when shutdown starts.
		BaseContext:       func(net.Listener) context.Context { return ctx },
		ReadHeaderTimeout: 5 * time.Second,
		ConnState:         silent.follow,
	}
	serveErr := make(chan error, 1)
	go func() { serveErr <- server.Serve(listener) }()
	logger.Info("listening", "addr", listener.Addr().String(), "version", version, "dev", cfg.Dev)

	if !cfg.Dev {
		if err := conn.Ready(listener.Addr().String(), version); err != nil {
			return err
		}
		go func() {
			logger.Info("stopping", "reason", conn.WaitForShutdown())
			stop()
		}()
	}

	select {
	case err := <-serveErr:
		return fmt.Errorf("serve: %w", err)
	case <-ctx.Done():
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	silent.close()
	// Together, because agents need their time to save, and a request may wait for
	// one of them.
	serverStopped := make(chan error, 1)
	go func() { serverStopped <- server.Shutdown(shutdownCtx) }()
	if err := errors.Join(app.Close(shutdownCtx), <-serverStopped); err != nil {
		return fmt.Errorf("shut down: %w", err)
	}
	logger.Info("stopped")
	return nil
}

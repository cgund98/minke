// Package hostports opens ports on this computer that lead to servers in sandboxes.
package hostports

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"strconv"
	"sync"
	"time"

	"github.com/cgund98/minke/backend/internal/domain/sandbox"
)

const (
	dialTimeout = 10 * time.Second
	// maxConnections is far more than a page opens. Each costs a program in the sandbox.
	maxConnections = 64
)

// Opener implements sandbox.HostPorts.
type Opener struct{ logger *slog.Logger }

var _ sandbox.HostPorts = Opener{}

// New returns an Opener.
func New(logger *slog.Logger) Opener { return Opener{logger: logger} }

// Open implements sandbox.HostPorts. Only this computer can connect.
func (o Opener) Open(preferred int, dial func(ctx context.Context) (sandbox.Connection, error)) (sandbox.HostPort, error) {
	listener, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(preferred))) //nolint:noctx // It returns at once.
	if err != nil && preferred != 0 {
		listener, err = net.Listen("tcp4", "127.0.0.1:0") //nolint:noctx // As above.
	}
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	p := &port{listener: listener, dial: dial, ctx: ctx, cancel: cancel, logger: o.logger, free: make(chan struct{}, maxConnections)}
	p.running.Go(p.accept)
	return p, nil
}

// port is one open port. Its goroutines end with Close.
type port struct {
	listener net.Listener
	dial     func(ctx context.Context) (sandbox.Connection, error)
	ctx      context.Context
	cancel   context.CancelFunc
	logger   *slog.Logger
	free     chan struct{} // Holds one for each connection.
	running  sync.WaitGroup
}

func (p *port) Number() int { return p.listener.Addr().(*net.TCPAddr).Port }

// Close also ends the connections.
func (p *port) Close() error {
	p.cancel()
	err := p.listener.Close()
	p.running.Wait()
	return err
}

func (p *port) accept() {
	for {
		select {
		case p.free <- struct{}{}:
		case <-p.ctx.Done():
			return
		}
		client, err := p.listener.Accept()
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil { // Such as too many open files. It passes.
			<-p.free
			select {
			case <-time.After(100 * time.Millisecond):
			case <-p.ctx.Done():
			}
			continue
		}
		p.running.Go(func() {
			defer func() { <-p.free }()
			p.serve(client.(*net.TCPConn))
		})
	}
}

func (p *port) serve(client *net.TCPConn) {
	defer client.Close() //nolint:errcheck // Nothing is left to do.
	ctx, cancel := context.WithTimeout(p.ctx, dialTimeout)
	server, err := p.dial(ctx)
	cancel()
	if err != nil {
		p.logger.Debug("could not connect to a server in a sandbox", "error", err)
		return
	}
	closeBoth := func() { _ = client.Close(); _ = server.Close() }
	defer closeBoth()
	stop := context.AfterFunc(p.ctx, closeBoth)
	defer stop()
	var sending sync.WaitGroup
	sending.Go(func() {
		_, _ = io.Copy(server, client)
		_ = server.CloseWrite() // The rest of the answer still comes.
	})
	// The server's end is the end: closing the client then ends the other copy too.
	_, _ = io.Copy(client, server)
	closeBoth()
	sending.Wait()
}

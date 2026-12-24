package attachments_test

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/internal/domain/attachment"
	"github.com/cgund98/minke/backend/internal/presentation/httpapi"
	"github.com/cgund98/minke/backend/internal/presentation/httpapi/attachments"
)

// disk keeps the last file, and nothing else is asked of it.
type disk struct {
	attachment.Disk
	content string
}

func (*disk) CheckExists(context.Context, string) error { return nil }

func (*disk) Find(string, string) (attachment.Attachment, error) {
	return attachment.Attachment{}, attachment.ErrNotFound
}

func (d *disk) Copy(_, id, name string, content io.Reader) (attachment.Attachment, error) {
	all, err := io.ReadAll(content)
	d.content = string(all)
	return attachment.Attachment{ID: id, Name: name, Kind: attachment.KindFile}, err
}

// pipes is a network in memory, so that the clock can be the test's own.
type pipes struct {
	incoming chan net.Conn
	closed   chan struct{}
}

func (p pipes) Accept() (net.Conn, error) {
	select {
	case conn := <-p.incoming:
		return conn, nil
	case <-p.closed:
		return nil, net.ErrClosed
	}
}

func (p pipes) Close() error { close(p.closed); return nil }

func (p pipes) Addr() net.Addr { return &net.TCPAddr{} }

func (p pipes) Dial(context.Context, string, string) (net.Conn, error) {
	client, server := net.Pipe()
	p.incoming <- server
	return client, nil
}

// Huma gives a body 5 seconds. A large file on a busy computer can need more.
func TestFileThatArrivesSlowly(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		logger := slog.New(slog.DiscardHandler)
		kept := &disk{}
		router := httpapi.NewRouter(httpapi.Options{Logger: logger})
		attachments.NewController(attachment.NewService(kept, kept, logger)).RegisterRoutes(router.API())
		network := pipes{incoming: make(chan net.Conn), closed: make(chan struct{})}
		server := &http.Server{Handler: router, ReadHeaderTimeout: time.Second}
		ended := make(chan struct{})
		go func() {
			defer close(ended)
			_ = server.Serve(network)
		}()
		transport := &http.Transport{DialContext: network.Dial}

		reader, writer := io.Pipe()
		go func() {
			_, _ = writer.Write([]byte("one "))
			time.Sleep(time.Minute) // On the test's own clock.
			_, _ = writer.Write([]byte("two"))
			_ = writer.Close()
		}()
		const path = "http://127.0.0.1/api/v1/sessions/s1/attachments/0f8b6c1e-5a2d-4c3b-9e7f-1a2b3c4d5e6f?name=slow.txt"
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPut, path, reader)
		require.NoError(t, err)
		res, err := transport.RoundTrip(req)
		require.NoError(t, err)
		answer, err := io.ReadAll(res.Body)
		require.NoError(t, err)
		require.NoError(t, res.Body.Close())
		assert.Equal(t, http.StatusOK, res.StatusCode, string(answer))
		assert.Equal(t, "one two", kept.content)
		assert.Contains(t, string(answer), "slow.txt")

		transport.CloseIdleConnections()
		require.NoError(t, server.Close())
		<-ended
	})
}

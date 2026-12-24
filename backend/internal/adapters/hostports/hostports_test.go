package hostports

import (
	"context"
	"io"
	"log/slog"
	"net"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/internal/domain/sandbox"
)

// echoServer answers with what it got once the client has said all.
func echoServer(t *testing.T) (address string) {
	t.Helper()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			connection, err := listener.Accept()
			if err != nil {
				return
			}
			go func() {
				defer connection.Close() //nolint:errcheck // A test.
				all, _ := io.ReadAll(connection)
				_, _ = connection.Write(append([]byte("got "), all...))
			}()
		}
	}()
	return listener.Addr().String()
}

func dialer(address string) func(context.Context) (sandbox.Connection, error) {
	return func(ctx context.Context) (sandbox.Connection, error) {
		connection, err := new(net.Dialer).DialContext(ctx, "tcp4", address)
		if err != nil {
			return nil, err
		}
		return connection.(*net.TCPConn), nil
	}
}

func connect(t *testing.T, number int) *net.TCPConn {
	t.Helper()
	connection, err := net.Dial("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(number)))
	require.NoError(t, err)
	t.Cleanup(func() { _ = connection.Close() })
	return connection.(*net.TCPConn)
}

func TestOpen(t *testing.T) {
	opener := New(slog.New(slog.DiscardHandler))
	first, err := opener.Open(0, dialer(echoServer(t)))
	require.NoError(t, err)
	// More than fit at once, one after another.
	for range maxConnections + 5 {
		connection := connect(t, first.Number())
		_, err = connection.Write([]byte("hello"))
		require.NoError(t, err)
		require.NoError(t, connection.CloseWrite())
		answer, err := io.ReadAll(connection)
		require.NoError(t, err)
		require.Equal(t, "got hello", string(answer))
	}

	second, err := opener.Open(first.Number(), dialer(echoServer(t)))
	require.NoError(t, err)
	assert.NotEqual(t, first.Number(), second.Number(), "a port that is taken is not an error")
	require.NoError(t, second.Close())

	// Closing does not wait for a client that stays.
	open := connect(t, first.Number())
	require.NoError(t, first.Close())
	_, err = open.Read(make([]byte, 1))
	require.Error(t, err)
	again, err := opener.Open(first.Number(), dialer("127.0.0.1:1"))
	require.NoError(t, err)
	assert.Equal(t, first.Number(), again.Number())
	nobody := connect(t, again.Number())
	_, err = nobody.Read(make([]byte, 1))
	require.Error(t, err, "without a server, the connection ends")
	require.NoError(t, again.Close())
}

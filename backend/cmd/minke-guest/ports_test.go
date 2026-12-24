package main

import (
	"bytes"
	"io"
	"net"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestListening(t *testing.T) {
	const table = `  sl  local_address rem_address   st tx_queue rx_queue
   0: 0100007F:1435 00000000:0000 0A 00000000:00000000
   1: 00000000:0BB8 00000000:0000 0A 00000000:00000000
   2: 0100007F:0BB9 0100007F:D431 01 00000000:00000000
   3: 0B00007F:0035 00000000:0000 0A 00000000:00000000
   4: 0100007F:9C40 00000000:0000 0A 00000000:00000000
   5: 00000000000000000000000001000000:1F90 00000000000000000000000000000000:0000 0A 00000000:00000000
`
	// Not a connection (3001), an address dial cannot reach (53), or a temporary port (40000).
	assert.Equal(t, []int{5173, 3000, 8080}, listening(strings.NewReader(table), 32768))
}

func TestDial(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	require.NoError(t, err)
	go func() {
		connection, err := listener.Accept()
		if err != nil {
			return
		}
		all, _ := io.ReadAll(connection) // Ends because dial passes on the end of its input.
		_, _ = connection.Write(append([]byte("got "), all...))
		_ = connection.Close()
	}()
	port := strconv.Itoa(listener.Addr().(*net.TCPAddr).Port)
	var out bytes.Buffer
	require.NoError(t, dial(port, strings.NewReader("hello"), &out))
	assert.Equal(t, "got hello", out.String())
	require.NoError(t, listener.Close())
	require.Error(t, dial(port, strings.NewReader(""), &out))
}

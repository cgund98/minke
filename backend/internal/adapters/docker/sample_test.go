package docker

import (
	"io"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/internal/domain/sandbox"
)

func TestDockerSampleAndDial(t *testing.T) {
	d := newRealDocker(t)
	ref := d.start(d.spec())
	// It listens on localhost only, as Vite does.
	const server = `use IO::Socket::INET;
		my $s = IO::Socket::INET->new(Listen => 5, LocalAddr => "127.0.0.1", LocalPort => 5173) or die;
		while (my $c = $s->accept) { local $/; my $all = <$c>; print $c "got $all"; close $c }`
	// Git brings perl along.
	running, err := d.Exec(t.Context(), ref, "server", sandbox.Command{Args: []string{"perl", "-e", server}})
	require.NoError(t, err)
	defer running.Close() //nolint:errcheck // The container goes.

	var sample sandbox.Sample
	require.Eventually(t, func() bool {
		sample, err = d.Sample(t.Context(), ref)
		return err == nil && len(sample.Listening) > 0
	}, 10*time.Second, 50*time.Millisecond)
	assert.Equal(t, []int{5173}, sample.Listening)
	assert.Greater(t, sample.MemoryUsed, int64(1<<20))
	assert.Less(t, sample.MemoryUsed, int64(512<<20))

	connection, err := d.Dial(t.Context(), ref, 5173)
	require.NoError(t, err)
	_, err = connection.Write([]byte("hello"))
	require.NoError(t, err)
	require.NoError(t, connection.CloseWrite())
	answer, err := io.ReadAll(connection)
	require.NoError(t, err)
	assert.Equal(t, "got hello", string(answer))
	require.NoError(t, connection.Close())

	nobody, err := d.Dial(t.Context(), ref, 5174)
	require.NoError(t, err)
	answer, err = io.ReadAll(nobody)
	require.NoError(t, err)
	assert.Empty(t, answer)
	require.NoError(t, nobody.Close())

	require.NoError(t, d.Stop(t.Context(), ref, time.Second))
	_, err = d.Sample(t.Context(), ref)
	require.ErrorIs(t, err, sandbox.ErrNotRunning)
}

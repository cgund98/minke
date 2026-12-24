package api

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/api/v1/events"
)

const eventsPath = "/api/v1/events/stream"

// openEvents opens the event stream. It returns once the server has answered,
// so everything published after that must arrive.
func (s *server) openEvents(t *testing.T) *bufio.Reader {
	t.Helper()
	return s.openStream(t, eventsPath)
}

// openStream opens a stream of server-sent events.
func (s *server) openStream(t *testing.T, path string) *bufio.Reader {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	t.Cleanup(cancel)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+s.addr+path, nil)
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	t.Cleanup(func() { _ = res.Body.Close() })
	require.Equal(t, http.StatusOK, res.StatusCode)
	require.Equal(t, "text/event-stream", res.Header.Get("Content-Type"))
	require.Equal(t, "no-cache", res.Header.Get("Cache-Control"))
	stream := bufio.NewReader(res.Body)
	// Vite's proxy passes on the headers only once something follows them.
	require.Equal(t, map[string]string{"": "open"}, readEvent(t, stream))
	return stream
}

// readEvent reads one server-sent event into its fields.
func readEvent(t *testing.T, stream *bufio.Reader) map[string]string {
	t.Helper()
	fields := map[string]string{}
	for {
		line, err := stream.ReadString('\n')
		require.NoError(t, err)
		line = strings.TrimSuffix(line, "\n")
		if line == "" {
			return fields
		}
		name, value, _ := strings.Cut(line, ": ")
		fields[name] = value
	}
}

func TestEventsReportHealthChecks(t *testing.T) {
	t.Parallel()
	s := startServer(t)
	streams := []*bufio.Reader{s.openEvents(t), s.openEvents(t)}

	s.do(t, http.MethodGet, "/api/v1/health", nil, nil)
	s.do(t, http.MethodGet, "/api/v1/health", nil, nil)

	var ids [2][]string
	for i, stream := range streams {
		for range 2 {
			fields := readEvent(t, stream)
			decoder := json.NewDecoder(strings.NewReader(fields["data"]))
			decoder.DisallowUnknownFields()
			var got events.Envelope[events.HealthCheckedPayload]
			require.NoError(t, decoder.Decode(&got), fields["data"])

			assert.Equal(t, "minke.health.v1.checked", fields["event"])
			assert.Equal(t, fields["event"], got.Type)
			assert.Equal(t, fields["id"], got.ID)
			assert.Equal(t, "1.0", got.SpecVersion)
			assert.Equal(t, "minke/health", got.Source)
			assert.Equal(t, "api", got.Subject)
			assert.WithinDuration(t, time.Now(), got.Time, time.Minute)
			assert.Equal(t, events.HealthCheckedPayload{Version: "dev"}, got.Data)
			ids[i] = append(ids[i], got.ID)
		}
	}
	assert.Equal(t, ids[0], ids[1], "both streams carry the same events")
	assert.NotEqual(t, ids[0][0], ids[0][1])
}

func TestEventsNeedTheToken(t *testing.T) {
	t.Parallel()
	s := startServer(t)

	res := s.do(t, http.MethodGet, eventsPath, nil, map[string]string{"Authorization": ""})

	require.Equal(t, http.StatusUnauthorized, res.status)
}

func TestStopsWithAnOpenEventStream(t *testing.T) {
	t.Parallel()
	s := startServer(t)
	stream := s.openEvents(t)

	s.send(t, `{"event":"shutdown"}`)

	_, err := stream.ReadByte()
	require.ErrorIs(t, err, io.EOF)
	s.waitForCleanExit(t)
}

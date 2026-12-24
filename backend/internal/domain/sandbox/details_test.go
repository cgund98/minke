package sandbox

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/internal/domain/events"
)

// fakeHostPorts gives out numbers from 50001 on.
type fakeHostPorts struct {
	next int
	open map[int]bool
	err  error
}

type fakeHostPort struct {
	number int
	from   *fakeHostPorts
}

func (f *fakeHostPorts) Open(preferred int, _ func(context.Context) (Connection, error)) (HostPort, error) {
	if f.err != nil {
		return nil, f.err
	}
	if preferred == 0 {
		f.next++
		preferred = 50000 + f.next
	}
	f.open[preferred] = true
	return fakeHostPort{preferred, f}, nil
}

func (p fakeHostPort) Number() int { return p.number }
func (p fakeHostPort) Close() error {
	delete(p.from.open, p.number)
	return nil
}

func TestDetailsOpenThePortsOfServers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld("install")
		ports := &fakeHostPorts{open: map[int]bool{}}
		w.hostPorts = ports
		service := w.start(t)
		synctest.Wait() // For the first probe. Nothing is measured before the runtime has answered.
		require.NoError(t, service.Create(t.Context(), "s"))
		look := func() Details {
			details, err := service.Details(t.Context(), "s")
			require.NoError(t, err)
			return details
		}
		w.runtime.listen(5173)
		assert.Empty(t, look().Ports, "it does not run")
		require.NoError(t, service.Do(t.Context(), "s", CommandStart))

		w.runtime.listen(5173, 3000, 5173)
		found := look()
		assert.Equal(t, []Port{{3000, 50001}, {5173, 50002}}, found.Ports)
		assert.Equal(t, found.Ports, look().Ports)
		assert.Equal(t, int64(5<<20), found.MemoryUsed)
		assert.Equal(t, 1, found.SetupDone)

		w.runtime.listen(3000)
		assert.Equal(t, []Port{{3000, 50001}}, look().Ports)
		assert.Equal(t, map[int]bool{50001: true}, ports.open)
		w.runtime.listen(5173)
		assert.Equal(t, []Port{{5173, 50002}}, look().Ports, "a server that is back has the same address")

		require.NoError(t, service.Do(t.Context(), "s", CommandRebuild))
		assert.Empty(t, ports.open, "they close with the sandbox")
		assert.Equal(t, []Port{{5173, 50002}}, look().Ports)

		// It dies by itself, and somebody notices.
		ref := w.runtime.refs()[0]
		require.NoError(t, w.runtime.change(ref, func(f *Facts) { f.State = StateStopped }))
		require.NoError(t, service.Do(t.Context(), "s", commandLook))
		assert.Empty(t, ports.open)

		require.NoError(t, service.Do(t.Context(), "s", CommandStart))
		ports.err = errors.New("too many open files")
		assert.Empty(t, look().Ports, "the rest is still worth showing")
		w.runtime.setBefore(func(_ context.Context, method string) error {
			if method == "sample" {
				return ErrUnavailable
			}
			return nil
		})
		assert.Zero(t, look().MemoryUsed)
		_, err := service.Details(t.Context(), "other")
		require.ErrorIs(t, err, ErrNoRecord)
		service.Close(t.Context())
	})
}

func TestManyPortsAreNotAllOpened(t *testing.T) {
	ports := &fakeHostPorts{open: map[int]bool{}}
	p := newProcesses(t.Context(), newFakeRuntime(), ports)
	ref := Ref{ID: "s"}
	require.NoError(t, p.openFor(t.Context(), ref, "boot"))
	var many []int
	for n := range 100 {
		many = append(many, 9000-n)
	}
	open, err := p.forward(ref, many)
	require.NoError(t, err)
	assert.Len(t, open, maxPorts)
	assert.Len(t, ports.open, maxPorts)
}

func TestChangesArePublished(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld()
		w.bus = events.NewBus()
		heard := w.bus.Subscribe()
		defer heard.Close()
		service := w.start(t)
		require.NoError(t, service.Create(t.Context(), "s"))
		require.NoError(t, service.Do(t.Context(), "s", CommandStart))
		synctest.Wait()
		var last events.Event
		for len(heard.Events()) > 0 {
			last = <-heard.Events()
		}
		assert.Equal(t, TypeChanged, last.Type)
		assert.Equal(t, "s", last.Subject)
		assert.Equal(t, PhaseRunning, last.Data.(ChangedPayload).Status.Phase)
		service.Close(t.Context())
	})
}

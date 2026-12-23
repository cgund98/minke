package events

import (
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// queued returns the IDs that wait in a subscription.
func queued(s *Subscription) []string {
	var ids []string
	for {
		select {
		case event := <-s.Events():
			ids = append(ids, event.ID)
		default:
			return ids
		}
	}
}

func TestBusDeliversToEverySubscriber(t *testing.T) {
	bus := NewBus()
	first, second := bus.Subscribe(), bus.Subscribe()

	bus.Publish(Event{ID: "1"})
	bus.Publish(Event{ID: "2"})

	assert.Equal(t, []string{"1", "2"}, queued(first))
	assert.Equal(t, []string{"1", "2"}, queued(second))
}

func TestBusDropsWhatNobodyHeard(t *testing.T) {
	bus := NewBus()

	bus.Publish(Event{ID: "1"})
	subscription := bus.Subscribe()
	bus.Publish(Event{ID: "2"})

	require.Equal(t, []string{"2"}, queued(subscription))
}

func TestSlowSubscriberLosesOnlyItsOwnOldestEvents(t *testing.T) {
	bus := newBus(2)
	slow, quick := bus.Subscribe(), bus.Subscribe()

	bus.Publish(Event{ID: "1"})
	assert.Equal(t, []string{"1"}, queued(quick))
	bus.Publish(Event{ID: "2"})
	bus.Publish(Event{ID: "3"})

	assert.True(t, slow.Missed())
	assert.False(t, slow.Missed(), "it is told once")
	assert.False(t, quick.Missed())
	assert.Equal(t, []string{"2", "3"}, queued(slow))
	assert.Equal(t, []string{"2", "3"}, queued(quick))
}

func TestClosedSubscriptionGetsNothing(t *testing.T) {
	bus := NewBus()
	closed, kept := bus.Subscribe(), bus.Subscribe()

	closed.Close()
	closed.Close()
	bus.Publish(Event{ID: "1"})

	assert.Empty(t, queued(closed))
	assert.Equal(t, []string{"1"}, queued(kept))
	assert.Len(t, bus.subscriptions, 1)
}

// With a queue of one, publishers, a reader, and Close all meet in Publish. The
// race detector watches, and a blocked publisher would hang the test.
func TestBusIsSafeForConcurrentUse(t *testing.T) {
	bus := newBus(1)
	reading := bus.Subscribe()
	stop := make(chan struct{})
	var reader, publishers sync.WaitGroup
	reader.Go(func() {
		for {
			select {
			case <-reading.Events():
			case <-stop:
				return
			}
		}
	})

	for range 8 {
		publishers.Go(func() {
			for range 200 {
				subscription := bus.Subscribe()
				bus.Publish(Event{ID: "1"})
				subscription.Close()
			}
		})
	}
	publishers.Wait()
	close(stop)
	reader.Wait()

	require.Len(t, bus.subscriptions, 1)
}

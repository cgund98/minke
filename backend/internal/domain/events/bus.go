package events

import (
	"sync"
	"sync/atomic"
)

// queueCapacity is how many events wait for one subscriber before it loses the
// oldest.
const queueCapacity = 1024

// Bus hands every published event to every current subscriber. It keeps
// nothing: an event published while nobody subscribes is gone.
type Bus struct {
	capacity int

	mu            sync.Mutex
	subscriptions map[*Subscription]struct{}
}

// NewBus returns a Bus without subscribers.
func NewBus() *Bus { return newBus(queueCapacity) }

func newBus(capacity int) *Bus {
	return &Bus{capacity: capacity, subscriptions: make(map[*Subscription]struct{})}
}

// Publish queues event for every subscriber. It never waits for one: when a
// queue is full, its oldest event is dropped.
func (b *Bus) Publish(event Event) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for subscription := range b.subscriptions {
		select {
		case subscription.queue <- event:
			continue
		default:
		}
		// The reader may empty the queue at any moment, so this must not wait.
		select {
		case <-subscription.queue:
			subscription.missed.Store(true)
		default:
		}
		// There is room now, because only Publish adds events, under the lock.
		subscription.queue <- event
	}
}

// HasSubscribers says whether anybody would hear of an event now.
func (b *Bus) HasSubscribers() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.subscriptions) > 0
}

// Subscribe returns a subscription to everything published from now on. The
// caller must close it.
func (b *Bus) Subscribe() *Subscription {
	subscription := &Subscription{bus: b, queue: make(chan Event, b.capacity)}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.subscriptions[subscription] = struct{}{}
	return subscription
}

// Subscription is one subscriber's own queue of events.
type Subscription struct {
	bus    *Bus
	queue  chan Event
	missed atomic.Bool
}

// Missed reports whether events were dropped since the last call. More events
// always follow a dropped one, so it is enough to ask after each.
func (s *Subscription) Missed() bool { return s.missed.Swap(false) }

// Events returns the queue. It is never closed, so a reader needs another
// reason to stop, such as its context.
func (s *Subscription) Events() <-chan Event { return s.queue }

// Close ends the subscription. Closing it again does nothing.
func (s *Subscription) Close() {
	s.bus.mu.Lock()
	defer s.bus.mu.Unlock()
	delete(s.bus.subscriptions, s)
}

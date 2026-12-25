package sandbox

import "sync"

// ChangeFeed tells readers of which sessions the sandbox changed. It carries their IDs and
// not values: a slow reader finds one entry per session, reads the latest status, and
// holds nobody up.
type ChangeFeed struct {
	mu            sync.Mutex
	subscriptions map[*ChangeSubscription]struct{}
}

func newChangeFeed() *ChangeFeed {
	return &ChangeFeed{subscriptions: make(map[*ChangeSubscription]struct{})}
}

// ChangeSubscription is one reader's set of sessions.
type ChangeSubscription struct {
	feed *ChangeFeed
	wake chan struct{}       // Holds one.
	ids  map[string]struct{} // Guarded by feed.mu.
}

// Wake receives when there is something to Take. It is never closed.
func (s *ChangeSubscription) Wake() <-chan struct{} { return s.wake }

// Take returns the IDs of the sessions that changed since the last call.
func (s *ChangeSubscription) Take() []string {
	s.feed.mu.Lock()
	defer s.feed.mu.Unlock()
	ids := make([]string, 0, len(s.ids))
	for id := range s.ids {
		ids = append(ids, id)
	}
	clear(s.ids)
	return ids
}

// Close ends the subscription.
func (s *ChangeSubscription) Close() {
	s.feed.mu.Lock()
	defer s.feed.mu.Unlock()
	delete(s.feed.subscriptions, s)
}

func (f *ChangeFeed) subscribe() *ChangeSubscription {
	s := &ChangeSubscription{feed: f, wake: make(chan struct{}, 1), ids: make(map[string]struct{})}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.subscriptions[s] = struct{}{}
	return s
}

func (f *ChangeFeed) changed(ids ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for s := range f.subscriptions {
		for _, id := range ids {
			s.ids[id] = struct{}{}
		}
		select {
		case s.wake <- struct{}{}:
		default: // It has been woken and has not looked yet.
		}
	}
}

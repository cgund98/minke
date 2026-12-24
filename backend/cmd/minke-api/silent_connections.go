package main

import (
	"net"
	"net/http"
	"sync"
)

// silentConnections are those on which nothing was sent yet. Browsers open some ahead of
// their requests. http.Server.Shutdown waits up to 5 seconds for one, which is all the
// time there is.
type silentConnections struct {
	mu      sync.Mutex
	open    map[net.Conn]struct{}
	closing bool
}

func newSilentConnections() *silentConnections {
	return &silentConnections{open: map[net.Conn]struct{}{}}
}

// follow is the server's ConnState.
func (s *silentConnections) follow(conn net.Conn, state http.ConnState) {
	s.mu.Lock()
	closing := s.closing
	if state == http.StateNew && !closing {
		s.open[conn] = struct{}{}
	} else {
		delete(s.open, conn)
	}
	s.mu.Unlock()
	if state == http.StateNew && closing {
		_ = conn.Close()
	}
}

// close closes them, and from now on every new connection too. Requests that have begun
// are left alone.
func (s *silentConnections) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closing = true
	for conn := range s.open {
		_ = conn.Close() // Does not wait: nothing was written to it.
	}
	clear(s.open)
}

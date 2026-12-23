// Package keyedlocks has a lock for each key, such as a session's ID.
package keyedlocks

import "sync"

// Locks is a lock per key. The zero value is ready.
type Locks struct {
	mu    sync.Mutex
	locks map[string]*keyedLock
}

type keyedLock struct {
	mu    sync.Mutex
	users int
}

// Lock waits for the lock of the key, and returns the function that unlocks.
func (k *Locks) Lock(key string) func() {
	k.mu.Lock()
	if k.locks == nil {
		k.locks = map[string]*keyedLock{}
	}
	lock := k.locks[key]
	if lock == nil {
		lock = &keyedLock{}
		k.locks[key] = lock
	}
	lock.users++
	k.mu.Unlock()
	lock.mu.Lock()
	return func() {
		lock.mu.Unlock()
		k.mu.Lock()
		defer k.mu.Unlock()
		if lock.users--; lock.users == 0 {
			delete(k.locks, key)
		}
	}
}

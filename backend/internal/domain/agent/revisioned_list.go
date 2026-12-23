package agent

import (
	"cmp"
	"crypto/rand"
	"reflect"
	"slices"
	"sync"
)

// Row is one row of a list.
type Row[T any] struct {
	Key      string
	Order    int64
	Revision uint64 // Of its last change.
	Value    T
}

// ListSnapshot is all of a list.
type ListSnapshot[T any] struct {
	ListID   string
	Revision uint64
	Rows     []Row[T]
}

// ListChange brings a reader that has PreviousRevision to Revision. A reader that
// has an older one, or another list, has missed something and needs a snapshot.
// One that has a newer one ignores the change.
type ListChange[T any] struct {
	ListID           string
	PreviousRevision uint64
	Revision         uint64
	Rows             []Row[T] // New and changed ones.
	Removed          []string // Keys.
}

// RevisionedList keeps the current rows, each with the revision of its last change.
type RevisionedList[T any] struct {
	id string

	mu       sync.Mutex
	revision uint64
	rows     map[string]Row[T]
}

// NewRevisionedList returns an empty list with an ID of its own.
func NewRevisionedList[T any]() *RevisionedList[T] {
	return &RevisionedList[T]{id: rand.Text(), rows: map[string]Row[T]{}}
}

// ReplaceRows makes rows the whole list, and returns what that changed, if
// anything.
func (l *RevisionedList[T]) ReplaceRows(rows []Row[T]) (change ListChange[T], changed bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	change = ListChange[T]{ListID: l.id, PreviousRevision: l.revision, Revision: l.revision + 1}
	present := make(map[string]bool, len(rows))
	for _, row := range rows {
		present[row.Key] = true
		if old, ok := l.rows[row.Key]; ok && old.Order == row.Order && reflect.DeepEqual(old.Value, row.Value) {
			continue
		}
		row.Revision = change.Revision
		l.rows[row.Key] = row
		change.Rows = append(change.Rows, row)
	}
	for key := range l.rows {
		if !present[key] {
			delete(l.rows, key)
			change.Removed = append(change.Removed, key)
		}
	}
	if len(change.Rows) == 0 && len(change.Removed) == 0 {
		return change, false
	}
	slices.Sort(change.Removed)
	l.revision = change.Revision
	return change, true
}

// ForgetBefore drops old rows. That is no change: readers keep theirs.
func (l *RevisionedList[T]) ForgetBefore(order int64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for key, row := range l.rows {
		if row.Order < order {
			delete(l.rows, key)
		}
	}
}

// Snapshot returns all rows, in order.
func (l *RevisionedList[T]) Snapshot() ListSnapshot[T] {
	l.mu.Lock()
	defer l.mu.Unlock()
	snapshot := ListSnapshot[T]{ListID: l.id, Revision: l.revision}
	for _, row := range l.rows {
		snapshot.Rows = append(snapshot.Rows, row)
	}
	slices.SortFunc(snapshot.Rows, func(a, b Row[T]) int {
		return cmp.Or(cmp.Compare(a.Order, b.Order), cmp.Compare(a.Key, b.Key))
	})
	return snapshot
}

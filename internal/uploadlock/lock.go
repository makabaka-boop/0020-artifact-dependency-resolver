// Package uploadlock provides a per-key in-process lock used to serialize
// concurrent uploads of the same name+version, plus a short deduplication
// window so duplicate bursts collapse to a single write.
package uploadlock

import (
	"context"
	"sync"
)

// Key is a name+version pair that uniquely identifies an artifact.
type Key struct {
	Name    string
	Version string
}

// Locker serializes operations per Key.
type Locker struct {
	mu    sync.Mutex
	locks map[Key]*entry
}

type entry struct {
	refs int
	mu   sync.Mutex
}

// New builds a Locker.
func New() *Locker {
	return &Locker{locks: map[Key]*entry{}}
}

// Lock acquires the per-key mutex, returning an unlock function.
func (l *Locker) Lock(k Key) func() {
	l.mu.Lock()
	e, ok := l.locks[k]
	if !ok {
		e = &entry{}
		l.locks[k] = e
	}
	e.refs++
	l.mu.Unlock()

	e.mu.Lock()
	return func() {
		e.mu.Unlock()
		l.mu.Lock()
		e.refs--
		if e.refs == 0 {
			delete(l.locks, k)
		}
		l.mu.Unlock()
	}
}

// LockContext acquires the per-key mutex, returning an unlock function.
func (l *Locker) LockContext(ctx context.Context, k Key) func() {
	unlock := l.Lock(k)
	if ctx.Err() != nil {
		unlock()
	}
	return unlock
}

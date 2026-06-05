package daemon

import "sync"

type instanceLocks struct {
	mu     sync.Mutex
	locked map[string]struct{}
}

func newInstanceLocks() *instanceLocks {
	return &instanceLocks{locked: map[string]struct{}{}}
}

func (l *instanceLocks) TryLock(id string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, ok := l.locked[id]; ok {
		return false
	}
	// This is intentionally an in-memory daemon lock. It prevents duplicate scheduling
	// inside one daemon process, but it is not visible to another daemon using the same DB.
	l.locked[id] = struct{}{}
	return true
}

func (l *instanceLocks) Unlock(id string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.locked, id)
}

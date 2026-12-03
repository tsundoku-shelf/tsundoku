package library

import "sync"

// Gate hands out one lock per library. A scan holds it for reading while it walks the folder and
// writes what it found; a format conversion holds it for writing while it swaps a file for its
// converted copy. Without it a scan could see the new file and the missing old one half way through a
// swap and treat them as a new book and a deleted one, losing the book's reading progress.
type Gate struct {
	mu    sync.Mutex
	locks map[int64]*sync.RWMutex
}

// For returns the lock of a library.
func (g *Gate) For(libID int64) *sync.RWMutex {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.locks == nil {
		g.locks = map[int64]*sync.RWMutex{}
	}
	l := g.locks[libID]
	if l == nil {
		l = &sync.RWMutex{}
		g.locks[libID] = l
	}
	return l
}

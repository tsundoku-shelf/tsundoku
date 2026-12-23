package pagecache

import (
	"container/list"
	"fmt"
	"os"
	"sync"

	"github.com/tsundoku-shelf/tsundoku/internal/media"
)

// archiveLRU keeps a few CBZ files open so page turns do not reopen and relist the archive.
// Entries are keyed by book id, size and mtime, so a changed file is reopened. It is safe for
// concurrent use; an evicted archive is closed once the last request using it is done.
type archiveLRU struct {
	mu    sync.Mutex
	max   int
	order *list.List // front = most recently used
	items map[string]*list.Element
}

type zipEntry struct {
	key     string
	id      int64
	arch    media.Archive
	pages   []string // in reading order
	refs    int
	evicted bool
	lru     *archiveLRU
}

func newArchiveLRU(max int) *archiveLRU {
	return &archiveLRU{max: max, order: list.New(), items: map[string]*list.Element{}}
}

// get returns the open archive of b; the caller must call release.
func (c *archiveLRU) get(b Book, st os.FileInfo) (*zipEntry, error) {
	key := fmt.Sprintf("%d/%d/%d", b.ID, st.Size(), st.ModTime().UnixNano())
	if e := c.lookup(key); e != nil {
		return e, nil
	}
	arch, err := media.OpenArchive(b.Path, b.Format) // outside the lock: this reads the file
	if err != nil {
		return nil, err
	}
	n := &zipEntry{key: key, id: b.ID, arch: arch, pages: media.PageNames(arch), lru: c}

	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.items[key]; ok { // a concurrent request was faster
		_ = arch.Close()
		e := el.Value.(*zipEntry)
		e.refs++
		c.order.MoveToFront(el)
		return e, nil
	}
	// Older versions of the same file are dead.
	for k, el := range c.items {
		if el.Value.(*zipEntry).id == b.ID {
			c.remove(k, el)
		}
	}
	n.refs = 1
	c.items[key] = c.order.PushFront(n)
	for c.order.Len() > c.max {
		last := c.order.Back()
		c.remove(last.Value.(*zipEntry).key, last)
	}
	return n, nil
}

func (c *archiveLRU) lookup(key string) *zipEntry {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.items[key]
	if !ok {
		return nil
	}
	c.order.MoveToFront(el)
	e := el.Value.(*zipEntry)
	e.refs++
	return e
}

// remove drops an entry; the caller holds c.mu.
func (c *archiveLRU) remove(key string, el *list.Element) {
	e := el.Value.(*zipEntry)
	c.order.Remove(el)
	delete(c.items, key)
	e.evicted = true
	if e.refs == 0 {
		_ = e.arch.Close()
	}
}

func (e *zipEntry) release() {
	e.lru.mu.Lock()
	defer e.lru.mu.Unlock()
	e.refs--
	if e.evicted && e.refs == 0 {
		_ = e.arch.Close()
	}
}

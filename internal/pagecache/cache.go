package pagecache

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	_ "golang.org/x/image/webp"

	"github.com/tsundoku-shelf/tsundoku/internal/media"
)

const (
	maxPageBytes = media.MaxPageBytes // larger page images are skipped
	// pageCacheLimit bounds <dataDir>/cache/pages; least recently used books go first.
	pageCacheLimit = 2 << 30
	// openArchives is how many CBZ files stay open for fast page turning.
	openArchives = 8
	// extractBatch is how many pages of a RAR/7z are held in memory at once while extracting, at most.
	extractBatch = 48
	// pageThumbWidth is the width of the thumbnails for the reader's page strip.
	pageThumbWidth = 160
)

// Limits for extracting a RAR/7z into the page cache. Variables so tests can lower them.
var (
	// extractBatchBytes bounds the page bytes held in memory at once.
	extractBatchBytes int64 = media.DefaultBatchBytes
	// extractMaxBytes and extractMaxPages bound what one book may unpack to on disk.
	extractMaxBytes int64 = 2 << 30
	extractMaxPages       = 10000
)

// Cache is the page cache below <dataDir>/cache/pages together with the open CBZ files.
// It is safe for concurrent use; there should be one per data directory.
type Cache struct {
	pagesDir   string // <dataDir>/cache/pages
	cacheLimit int64
	zips       *archiveLRU
	locks      sync.Map   // book id -> *sync.Mutex, serialises building one book's page cache
	trimMu     sync.Mutex // one cache cleanup at a time
	thumbsMade atomic.Int64
}

// New returns the page cache of the data directory.
func New(dataDir string) *Cache {
	return &Cache{pagesDir: filepath.Join(dataDir, "cache", "pages"),
		cacheLimit: pageCacheLimit, zips: newArchiveLRU(openArchives)}
}

// Book is a comic archive to read.
type Book struct {
	ID     int64
	Path   string
	Format media.Format
}

// Dim is the size of a page image, 0x0 if it cannot be read.
type Dim struct {
	W int `json:"w"`
	H int `json:"h"`
}

// Meta is meta.json in a book's cache folder. It is valid for exactly one version of the file.
type Meta struct {
	Size      int64 `json:"size"`
	MTime     int64 `json:"mtime"` // unix nanoseconds
	Pages     []Dim `json:"pages"`
	Extracted bool  `json:"extracted"` // page images are on disk as 0001.img, 0002.img, ...
}

func (m *Meta) matches(st os.FileInfo) bool {
	return m != nil && m.Size == st.Size() && m.MTime == st.ModTime().UnixNano()
}

func (c *Cache) bookDir(id int64) string {
	return filepath.Join(c.pagesDir, strconv.FormatInt(id, 10))
}

func (c *Cache) bookLock(id int64) *sync.Mutex {
	l, _ := c.locks.LoadOrStore(id, &sync.Mutex{})
	return l.(*sync.Mutex)
}

func readMeta(dir string) *Meta {
	data, err := os.ReadFile(filepath.Join(dir, "meta.json"))
	if err != nil {
		return nil
	}
	var m Meta
	if json.Unmarshal(data, &m) != nil {
		return nil
	}
	return &m
}

// touch marks the cache folder as recently used, at most once a minute to keep it cheap.
func touch(dir string) {
	p := filepath.Join(dir, "meta.json")
	if st, err := os.Stat(p); err == nil && time.Since(st.ModTime()) > time.Minute {
		now := time.Now()
		_ = os.Chtimes(p, now, now)
	}
}

// Meta returns the page list of the book, building the disk cache if it is missing or stale.
// For ZIPs the cache holds only the dimensions; for RAR and 7z, which cannot be read page by page,
// it also holds every page image (index-based names, never derived from archive entry names).
func (c *Cache) Meta(b Book, st os.FileInfo) (*Meta, error) {
	dir := c.bookDir(b.ID)
	if m := readMeta(dir); m.matches(st) {
		touch(dir)
		return m, nil
	}
	l := c.bookLock(b.ID)
	l.Lock()
	defer l.Unlock()
	if m := readMeta(dir); m.matches(st) { // built by a concurrent request
		return m, nil
	}
	m, err := c.build(b, st)
	if err != nil {
		return nil, err
	}
	c.trim(b.ID)
	return m, nil
}

func (c *Cache) build(b Book, st os.FileInfo) (*Meta, error) {
	if err := os.MkdirAll(c.pagesDir, 0o755); err != nil {
		return nil, err
	}
	arch, err := media.OpenArchive(b.Path, b.Format)
	if err != nil {
		return nil, err
	}
	defer arch.Close()
	names := media.PageNames(arch)
	m := &Meta{Size: st.Size(), MTime: st.ModTime().UnixNano(), Pages: make([]Dim, len(names))}
	m.Extracted = media.ArchiveKind(b.Path, b.Format) != media.CBZ

	tmp := c.bookDir(b.ID) + ".tmp"
	_ = os.RemoveAll(tmp)
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			_ = os.RemoveAll(tmp)
		}
	}()

	if m.Extracted {
		if len(names) > extractMaxPages {
			return nil, fmt.Errorf("too many pages (%d, limit %d)", len(names), extractMaxPages)
		}
		index := make(map[string]int, len(names))
		for i, n := range names {
			index[n] = i
		}
		var total int64
		_, err := media.ReadEach(arch, names, maxPageBytes, extractBatchBytes, extractBatch, func(n string, data []byte) error {
			total += int64(len(data))
			if total > extractMaxBytes {
				return fmt.Errorf("archive unpacks to more than %d MiB", extractMaxBytes>>20)
			}
			i := index[n]
			m.Pages[i] = DimsOf(data)
			return os.WriteFile(filepath.Join(tmp, pageFile(i+1)), data, 0o644)
		})
		if err != nil {
			return nil, err
		}
	} else {
		// ZIP: read the page headers with a few workers.
		jobs := make(chan int)
		var wg sync.WaitGroup
		for range 4 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := range jobs {
					if files, _ := arch.ReadFiles([]string{names[i]}, maxPageBytes); files != nil {
						m.Pages[i] = DimsOf(files[names[i]])
					}
				}
			}()
		}
		for i := range names {
			jobs <- i
		}
		close(jobs)
		wg.Wait()
	}

	// meta.json is written last; the folder only becomes visible under its final name afterwards.
	data, _ := json.Marshal(m)
	if err := os.WriteFile(filepath.Join(tmp, "meta.json"), data, 0o644); err != nil {
		return nil, err
	}
	dir := c.bookDir(b.ID)
	if err := os.RemoveAll(dir); err != nil {
		return nil, err
	}
	if err := os.Rename(tmp, dir); err != nil {
		return nil, err
	}
	ok = true
	return m, nil
}

func pageFile(n int) string { return fmt.Sprintf("%04d.img", n) }

// DimsOf reads the image size from the header; 0x0 if the format is unknown or the data broken.
func DimsOf(data []byte) Dim {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return Dim{}
	}
	return Dim{W: cfg.Width, H: cfg.Height}
}

// trim deletes the least recently used book folders until the cache is below its limit.
// The folder of book keep (just built) is never removed.
func (c *Cache) trim(keep int64) {
	c.trimMu.Lock()
	defer c.trimMu.Unlock()
	entries, err := os.ReadDir(c.pagesDir)
	if err != nil {
		return
	}
	type dirInfo struct {
		path string
		size int64
		used time.Time
	}
	var dirs []dirInfo
	var total int64
	for _, e := range entries {
		p := filepath.Join(c.pagesDir, e.Name())
		if !e.IsDir() {
			continue
		}
		var size int64
		_ = filepath.WalkDir(p, func(_ string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				if fi, err := d.Info(); err == nil {
					size += fi.Size()
				}
			}
			return nil
		})
		used := time.Time{} // no meta.json: leftover of a failed build, goes first
		if fi, err := os.Stat(filepath.Join(p, "meta.json")); err == nil {
			used = fi.ModTime()
		} else if fi, err := e.Info(); err == nil && time.Since(fi.ModTime()) < time.Hour {
			continue // a build may be in progress
		}
		total += size
		if e.Name() != strconv.FormatInt(keep, 10) {
			dirs = append(dirs, dirInfo{p, size, used})
		}
	}
	sort.Slice(dirs, func(i, j int) bool { return dirs[i].used.Before(dirs[j].used) })
	for _, d := range dirs {
		if total <= c.cacheLimit {
			break
		}
		if os.RemoveAll(d.path) == nil {
			total -= d.size
		}
	}
}

package speech

import (
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// cache keeps generated audio as <dir>/<first two of the key>/<key>.mp3. The modification time is
// the time of the last use; above max bytes the least recently used files go.
type cache struct {
	dir string
	max int64 // 0: nothing is kept

	mu      sync.Mutex
	size    int64
	counted bool
}

func (c *cache) path(key string) string { return filepath.Join(c.dir, key[:2], key+".mp3") }

func (c *cache) get(key string) []byte {
	p := c.path(key)
	data, err := os.ReadFile(p)
	if err != nil || len(data) == 0 {
		return nil
	}
	// At most once a minute, to keep it cheap.
	if st, err := os.Stat(p); err == nil && time.Since(st.ModTime()) > time.Minute {
		now := time.Now()
		_ = os.Chtimes(p, now, now)
	}
	return data
}

func (c *cache) put(key string, data []byte) {
	if int64(len(data)) > c.max {
		return
	}
	if err := c.write(c.path(key), data); err != nil {
		slog.Warn("speech: caching audio failed", "err", err)
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.size += int64(len(data))
	if !c.counted || c.size > c.max {
		c.trim()
	}
}

// write puts the file in place atomically.
func (c *cache) write(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), "*.tmp")
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		_ = os.Remove(f.Name())
	}
	return err
}

// trim counts the cache and, above the limit, removes the least recently used files until it is
// a tenth below, so that not every new sentence cleans up again.
func (c *cache) trim() {
	type file struct {
		path string
		size int64
		used time.Time
	}
	var files []file
	var total int64
	_ = filepath.WalkDir(c.dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		if strings.HasSuffix(path, ".tmp") {
			if time.Since(info.ModTime()) > time.Hour {
				_ = os.Remove(path) // left over from a crash
			}
			return nil
		}
		files = append(files, file{path, info.Size(), info.ModTime()})
		total += info.Size()
		return nil
	})
	if total > c.max {
		sort.Slice(files, func(i, j int) bool { return files[i].used.Before(files[j].used) })
		for _, f := range files {
			if total <= c.max/10*9 {
				break
			}
			if os.Remove(f.path) == nil {
				total -= f.size
			}
		}
	}
	c.size, c.counted = total, true
}

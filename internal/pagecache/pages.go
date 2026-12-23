package pagecache

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/tsundoku-shelf/tsundoku/internal/media"
)

// ErrNoPage says that the book has no page with that number, or that the page cannot be read.
var ErrNoPage = errors.New("page not found")

// memPage is a page held in memory.
type memPage struct{ *bytes.Reader }

func (memPage) Close() error { return nil }

// OpenPage opens the image of page n (1-based); name is its name in a ZIP, for the content type.
func (c *Cache) OpenPage(b Book, st os.FileInfo, n int) (content io.ReadSeekCloser, name string, err error) {
	if media.ArchiveKind(b.Path, b.Format) == media.CBZ {
		e, err := c.zips.get(b, st)
		if err != nil {
			return nil, "", err
		}
		defer e.release()
		if n > len(e.pages) {
			return nil, "", ErrNoPage
		}
		name = e.pages[n-1]
		files, err := e.arch.ReadFiles([]string{name}, maxPageBytes)
		data, have := files[name]
		if err != nil || !have {
			return nil, "", ErrNoPage
		}
		return memPage{bytes.NewReader(data)}, name, nil
	}
	m, err := c.Meta(b, st)
	if err != nil {
		return nil, "", err
	}
	if n > len(m.Pages) {
		return nil, "", ErrNoPage
	}
	f, err := os.Open(filepath.Join(c.bookDir(b.ID), pageFile(n)))
	if err != nil {
		return nil, "", ErrNoPage
	}
	return f, "", nil
}

func thumbFile(n int) string { return fmt.Sprintf("%04d.jpg", n) }

// Thumb returns thumbnail n from the cache, creating it on first use.
func (c *Cache) Thumb(b Book, st os.FileInfo, m *Meta, n int) ([]byte, error) {
	if data, err := os.ReadFile(filepath.Join(c.bookDir(b.ID), "thumbs", thumbFile(n))); err == nil {
		return data, nil
	}
	return c.makeThumb(b, st, m, n)
}

// makeThumb renders thumbnail n and stores it, unless the cache folder was rebuilt meanwhile.
func (c *Cache) makeThumb(b Book, st os.FileInfo, m *Meta, n int) ([]byte, error) {
	var src []byte
	if m.Extracted {
		var err error
		if src, err = os.ReadFile(filepath.Join(c.bookDir(b.ID), pageFile(n))); err != nil {
			return nil, err
		}
	} else {
		e, err := c.zips.get(b, st)
		if err != nil {
			return nil, err
		}
		defer e.release()
		if n > len(e.pages) {
			return nil, errors.New("page out of range")
		}
		name := e.pages[n-1]
		files, err := e.arch.ReadFiles([]string{name}, maxPageBytes)
		if err != nil || files[name] == nil {
			return nil, fmt.Errorf("reading page: %v", err)
		}
		src = files[name]
	}
	data, err := media.ThumbnailAt(src, pageThumbWidth)
	if err != nil {
		return nil, err
	}
	// Store only if the folder still belongs to this version of the file; a rebuild holds the same lock.
	l := c.bookLock(b.ID)
	l.Lock()
	if readMeta(c.bookDir(b.ID)).matches(st) {
		_ = media.WriteFileAtomic(filepath.Join(c.bookDir(b.ID), "thumbs", thumbFile(n)), data)
	}
	l.Unlock()
	if c.thumbsMade.Add(1)%64 == 0 {
		c.trim(b.ID)
	}
	return data, nil
}

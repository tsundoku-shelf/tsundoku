package postag

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"embed"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"sort"
	"sync"
)

//go:embed models/*.bin.gz
var modelFS embed.FS

const magic = "TPT1"

var (
	// ErrNoModel is returned for a language without a model.
	ErrNoModel = errors.New("postag: no model for this language")

	loaded sync.Map // lang -> *loadResult
)

type loadResult struct {
	once sync.Once
	t    *Tagger
	err  error
}

// Load returns the tagger of a language ("de" or "en"). The embedded model is read on the first call
// only; it is safe for concurrent use.
func Load(lang string) (*Tagger, error) {
	v, _ := loaded.LoadOrStore(lang, &loadResult{})
	r := v.(*loadResult)
	r.once.Do(func() {
		b, err := modelFS.ReadFile("models/" + lang + ".bin.gz")
		if err != nil {
			r.err = ErrNoModel
			return
		}
		r.t, r.err = Read(bytes.NewReader(b))
	})
	return r.t, r.err
}

// Write serialises the tagger (gzip). Format: magic, tag count, tags, scale, tagdict, features; every
// feature is its key and (class, weight) pairs, sorted by key so that gzip finds the common prefixes.
func (t *Tagger) Write(w io.Writer) error {
	gz, err := gzip.NewWriterLevel(w, gzip.BestCompression)
	if err != nil {
		return err
	}
	bw := bufio.NewWriter(gz)
	var tmp [binary.MaxVarintLen64]byte
	uv := func(v uint64) { bw.Write(tmp[:binary.PutUvarint(tmp[:], v)]) }
	sv := func(v int64) { bw.Write(tmp[:binary.PutVarint(tmp[:], v)]) }
	str := func(s string) { uv(uint64(len(s))); bw.WriteString(s) }

	bw.WriteString(magic)
	uv(uint64(len(t.tags)))
	for _, tag := range t.tags {
		str(tag)
	}
	binary.Write(bw, binary.LittleEndian, t.scale)

	words := make([]string, 0, len(t.tagdict))
	for w := range t.tagdict {
		words = append(words, w)
	}
	sort.Strings(words)
	uv(uint64(len(words)))
	for _, w := range words {
		str(w)
		bw.WriteByte(t.tagdict[w])
	}

	keys := make([]string, 0, len(t.weights))
	for k := range t.weights {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	uv(uint64(len(keys)))
	for _, k := range keys {
		str(k)
		ws := t.weights[k]
		n := 0
		for _, v := range ws {
			if v != 0 {
				n++
			}
		}
		uv(uint64(n))
		for c, v := range ws {
			if v != 0 {
				bw.WriteByte(byte(c))
				sv(int64(v))
			}
		}
	}
	if err := bw.Flush(); err != nil {
		return err
	}
	return gz.Close()
}

// Read loads a tagger written by Write.
func Read(r io.Reader) (*Tagger, error) {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return nil, err
	}
	defer gz.Close()
	br := bufio.NewReaderSize(gz, 1<<20)
	head := make([]byte, len(magic))
	if _, err := io.ReadFull(br, head); err != nil || string(head) != magic {
		return nil, errors.New("postag: not a model file")
	}
	var rerr error
	uv := func() uint64 {
		v, err := binary.ReadUvarint(br)
		if err != nil && rerr == nil {
			rerr = err
		}
		return v
	}
	sv := func() int64 {
		v, err := binary.ReadVarint(br)
		if err != nil && rerr == nil {
			rerr = err
		}
		return v
	}
	str := func() string {
		n := uv()
		if rerr != nil || n > 1<<16 {
			rerr = errors.New("postag: corrupt model")
			return ""
		}
		b := make([]byte, n)
		if _, err := io.ReadFull(br, b); err != nil && rerr == nil {
			rerr = err
		}
		return string(b)
	}
	t := &Tagger{}
	nt := int(uv())
	if rerr != nil || nt == 0 || nt > 64 {
		return nil, errors.New("postag: corrupt model")
	}
	for i := 0; i < nt; i++ {
		t.tags = append(t.tags, str())
	}
	var bits uint32
	if err := binary.Read(br, binary.LittleEndian, &bits); err != nil {
		return nil, err
	}
	t.scale = math.Float32frombits(bits)
	nd := int(uv())
	t.tagdict = make(map[string]uint8, nd)
	for i := 0; i < nd && rerr == nil; i++ {
		w := str()
		b, err := br.ReadByte()
		if err != nil {
			return nil, err
		}
		t.tagdict[w] = b
	}
	nf := int(uv())
	if rerr != nil || nf > 1<<24 {
		return nil, errors.New("postag: corrupt model")
	}
	t.weights = make(map[string][]int16, nf)
	for i := 0; i < nf && rerr == nil; i++ {
		k := str()
		n := int(uv())
		ws := make([]int16, nt)
		for j := 0; j < n && rerr == nil; j++ {
			c, err := br.ReadByte()
			if err != nil {
				return nil, err
			}
			v := sv()
			if int(c) >= nt {
				return nil, fmt.Errorf("postag: corrupt model")
			}
			ws[c] = int16(v)
		}
		t.weights[k] = ws
	}
	if rerr != nil {
		return nil, rerr
	}
	return t, nil
}

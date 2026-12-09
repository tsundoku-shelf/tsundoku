package dictionary

import (
	"compress/gzip"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
)

// The word frequency lists come from wordfreq (https://github.com/rspeer/wordfreq, data licence
// CC BY-SA 4.0, Robyn Speer) in its "cBpack" format: a gzipped msgpack list whose first element
// is a header {"format": "cB", "version": 1} and whose element i (i >= 1) lists the words with a
// frequency of -(i-1) centibels, i.e. 10^(-(i-1)/100) of all tokens. The Zipf value (log10 of the
// frequency per billion words) of those words is 9 - (i-1)/100.

const (
	maxCBPackSize = 256 << 20 // decompressed; the large German list is about 7 MB
	maxMsgDepth   = 8
)

// ReadCBPack decodes a gzipped cBpack list and calls fn for every word with its Zipf frequency.
func ReadCBPack(r io.Reader, fn func(word string, zipf float64)) error {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return fmt.Errorf("frequency list: %w", err)
	}
	defer gz.Close()
	data, err := io.ReadAll(io.LimitReader(gz, maxCBPackSize+1))
	if err != nil {
		return fmt.Errorf("frequency list: %w", err)
	}
	if len(data) > maxCBPackSize {
		return errors.New("frequency list: too large")
	}
	d := &msgDecoder{b: data}
	n, err := d.arrayLen()
	if err != nil {
		return fmt.Errorf("frequency list: %w", err)
	}
	if n < 2 {
		return errors.New("frequency list: empty")
	}
	// Header: a map with format "cB".
	hdr, err := d.value(0)
	if err != nil {
		return fmt.Errorf("frequency list: %w", err)
	}
	if m, ok := hdr.(map[string]any); !ok || m["format"] != "cB" {
		return errors.New("frequency list: not a cBpack file")
	}
	for i := 1; i < n; i++ {
		m, err := d.arrayLen()
		if err != nil {
			return fmt.Errorf("frequency list: %w", err)
		}
		zipf := 9 - float64(i-1)/100
		for j := 0; j < m; j++ {
			w, err := d.str()
			if err != nil {
				return fmt.Errorf("frequency list: %w", err)
			}
			fn(w, zipf)
		}
	}
	return nil
}

// msgDecoder reads the small part of msgpack that cBpack files use: arrays, maps, strings,
// integers, booleans and nil.
type msgDecoder struct {
	b   []byte
	pos int
}

var errShort = errors.New("truncated msgpack data")

func (d *msgDecoder) take(n int) ([]byte, error) {
	if n < 0 || d.pos+n > len(d.b) {
		return nil, errShort
	}
	s := d.b[d.pos : d.pos+n]
	d.pos += n
	return s, nil
}

func (d *msgDecoder) byte() (byte, error) {
	s, err := d.take(1)
	if err != nil {
		return 0, err
	}
	return s[0], nil
}

func (d *msgDecoder) arrayLen() (int, error) {
	t, err := d.byte()
	if err != nil {
		return 0, err
	}
	switch {
	case t >= 0x90 && t <= 0x9f:
		return int(t & 0x0f), nil
	case t == 0xdc:
		s, err := d.take(2)
		if err != nil {
			return 0, err
		}
		return int(binary.BigEndian.Uint16(s)), nil
	case t == 0xdd:
		s, err := d.take(4)
		if err != nil {
			return 0, err
		}
		return int(binary.BigEndian.Uint32(s)), nil
	}
	return 0, fmt.Errorf("msgpack: expected an array, got 0x%02x", t)
}

func (d *msgDecoder) str() (string, error) {
	t, err := d.byte()
	if err != nil {
		return "", err
	}
	return d.strBody(t)
}

func (d *msgDecoder) strBody(t byte) (string, error) {
	var n int
	switch {
	case t >= 0xa0 && t <= 0xbf:
		n = int(t & 0x1f)
	case t == 0xd9:
		b, err := d.byte()
		if err != nil {
			return "", err
		}
		n = int(b)
	case t == 0xda:
		s, err := d.take(2)
		if err != nil {
			return "", err
		}
		n = int(binary.BigEndian.Uint16(s))
	case t == 0xdb:
		s, err := d.take(4)
		if err != nil {
			return "", err
		}
		n = int(binary.BigEndian.Uint32(s))
	default:
		return "", fmt.Errorf("msgpack: expected a string, got 0x%02x", t)
	}
	s, err := d.take(n)
	return string(s), err
}

// value decodes any supported value; maps become map[string]any, arrays []any.
func (d *msgDecoder) value(depth int) (any, error) {
	if depth > maxMsgDepth {
		return nil, errors.New("msgpack: nested too deeply")
	}
	t, err := d.byte()
	if err != nil {
		return nil, err
	}
	be := func(n int) (uint64, error) {
		s, err := d.take(n)
		if err != nil {
			return 0, err
		}
		var v uint64
		for _, c := range s {
			v = v<<8 | uint64(c)
		}
		return v, nil
	}
	switch {
	case t < 0x80:
		return int64(t), nil
	case t >= 0xe0:
		return int64(int8(t)), nil
	case t >= 0xa0 && t <= 0xbf, t == 0xd9, t == 0xda, t == 0xdb:
		return d.strBody(t)
	case t == 0xc0:
		return nil, nil
	case t == 0xc2:
		return false, nil
	case t == 0xc3:
		return true, nil
	case t == 0xcc, t == 0xcd, t == 0xce, t == 0xcf:
		v, err := be(1 << (t - 0xcc))
		return int64(v), err
	case t == 0xd0, t == 0xd1, t == 0xd2, t == 0xd3:
		n := 1 << (t - 0xd0)
		v, err := be(n)
		return int64(v<<(64-8*n)) >> (64 - 8*n), err
	case t == 0xca:
		v, err := be(4)
		return float64(math.Float32frombits(uint32(v))), err
	case t == 0xcb:
		v, err := be(8)
		return math.Float64frombits(v), err
	case t >= 0x90 && t <= 0x9f, t == 0xdc, t == 0xdd:
		d.pos--
		n, err := d.arrayLen()
		if err != nil {
			return nil, err
		}
		if n > len(d.b)-d.pos {
			return nil, errShort
		}
		out := make([]any, 0, n)
		for i := 0; i < n; i++ {
			v, err := d.value(depth + 1)
			if err != nil {
				return nil, err
			}
			out = append(out, v)
		}
		return out, nil
	case t >= 0x80 && t <= 0x8f, t == 0xde, t == 0xdf:
		var n int
		switch t {
		case 0xde:
			v, err := be(2)
			if err != nil {
				return nil, err
			}
			n = int(v)
		case 0xdf:
			v, err := be(4)
			if err != nil {
				return nil, err
			}
			n = int(v)
		default:
			n = int(t & 0x0f)
		}
		if n > len(d.b)-d.pos {
			return nil, errShort
		}
		out := make(map[string]any, n)
		for i := 0; i < n; i++ {
			k, err := d.str()
			if err != nil {
				return nil, err
			}
			v, err := d.value(depth + 1)
			if err != nil {
				return nil, err
			}
			out[k] = v
		}
		return out, nil
	}
	return nil, fmt.Errorf("msgpack: unsupported type 0x%02x", t)
}

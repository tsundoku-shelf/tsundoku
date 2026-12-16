package media

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/hex"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"github.com/tsundoku-shelf/tsundoku/internal/toolenv"
)

// mutool (MuPDF) renders PDF covers and reads the page count and info dictionary.
// It ships with the Docker image; without it PDFs are still listed, just without a cover.
var (
	mutoolOnce sync.Once
	mutoolPath string
)

func mutool() string {
	mutoolOnce.Do(func() { mutoolPath, _ = exec.LookPath("mutool") })
	return mutoolPath
}

// mutoolCmd builds a mutool command with a minimal environment and resource limits.
func mutoolCmd(ctx context.Context, tool string, args ...string) *exec.Cmd {
	name, argv := toolenv.Command(tool, args, true)
	cmd := exec.CommandContext(ctx, name, argv...)
	cmd.Env = toolenv.Env()
	return cmd
}

// ReadPDF reads the info dictionary, the page count and renders page 1 as the cover.
func ReadPDF(p string) (*Meta, error) {
	m := &Meta{}
	tool := mutool()
	if tool == "" {
		m.PageCount = countPDFPages(p)
		return m, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	if out, err := showPDF(ctx, tool, p, "trailer/Root/Pages/Count"); err == nil {
		m.PageCount, _ = strconv.Atoi(strings.TrimSpace(string(out)))
	}
	if out, err := showPDF(ctx, tool, p, "trailer/Info"); err == nil {
		info := parsePDFDict(out)
		m.Title = info["Title"]
		if a := info["Author"]; a != "" {
			for _, name := range splitAuthors(a) {
				m.Authors = append(m.Authors, Person{Name: name, Role: "author"})
			}
		}
		m.Summary = info["Subject"]
		if d := info["CreationDate"]; len(d) >= 6 { // D:YYYYMMDD...
			d = strings.TrimPrefix(d, "D:")
			if y, err := strconv.Atoi(d[:4]); err == nil && y > 1900 {
				m.Year = y
				m.ReleaseDate = d[:4]
			}
		}
	}

	tmp, err := os.MkdirTemp("", "tsundoku-pdf-*")
	if err != nil {
		return m, nil
	}
	defer os.RemoveAll(tmp)
	out := filepath.Join(tmp, "cover.png")
	if err := mutoolCmd(ctx, tool, "draw", "-q", "-w", "800", "-h", "1600", "-o", out, p, "1").Run(); err == nil {
		m.Cover, _ = os.ReadFile(out)
	}
	return m, nil
}

// maxShowBytes caps what is read from mutool show.
const maxShowBytes = 64 << 10

// showPDF runs mutool show and returns at most maxShowBytes of its output.
func showPDF(ctx context.Context, tool, p, obj string) ([]byte, error) {
	cmd := mutoolCmd(ctx, tool, "show", p, obj)
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	out, _ := io.ReadAll(io.LimitReader(pipe, maxShowBytes))
	_, _ = io.Copy(io.Discard, io.LimitReader(pipe, 0))
	_ = pipe.Close() // a chatty tool gets SIGPIPE instead of filling memory
	if err := cmd.Wait(); err != nil && len(out) < maxShowBytes {
		return nil, err
	}
	return out, nil
}

// splitAuthors splits "A; B", "A & B" and "A and B" into names.
func splitAuthors(s string) []string {
	s = strings.NewReplacer(" & ", ";", " and ", ";", " und ", ";").Replace(s)
	var out []string
	for _, part := range strings.Split(s, ";") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

var pdfPageRe = regexp.MustCompile(`/Type\s*/Page[^s]`)

// countPDFPages is the fallback when mutool is missing. It only finds pages that are not inside
// compressed object streams, so it returns 0 when unsure.
func countPDFPages(p string) int {
	st, err := os.Stat(p)
	if err != nil || st.Size() > 256<<20 {
		return 0
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return 0
	}
	return len(pdfPageRe.FindAllIndex(data, -1))
}

// parsePDFDict parses the top-level string entries of a PDF dictionary such as
// <</Title(Foo)/Author<FEFF0041>>>. Non-string values are ignored.
func parsePDFDict(b []byte) map[string]string {
	out := map[string]string{}
	s := string(bytes.TrimSpace(b))
	s = strings.TrimPrefix(s, "<<")
	i := 0
	for i < len(s) {
		if s[i] != '/' {
			i++
			continue
		}
		j := i + 1
		for j < len(s) && !strings.ContainsRune("/([< \r\n\t>", rune(s[j])) {
			j++
		}
		key := s[i+1 : j]
		for j < len(s) && strings.ContainsRune(" \r\n\t", rune(s[j])) {
			j++
		}
		if j >= len(s) {
			break
		}
		switch {
		case s[j] == '(':
			val, end := pdfLiteral(s, j)
			out[key] = strings.TrimSpace(decodePDFText(val))
			i = end
		case s[j] == '<' && (j+1 >= len(s) || s[j+1] != '<'):
			end := strings.IndexByte(s[j:], '>')
			if end < 0 {
				return out
			}
			raw, _ := hex.DecodeString(strings.Join(strings.Fields(s[j+1:j+end]), ""))
			out[key] = strings.TrimSpace(decodePDFText(raw))
			i = j + end + 1
		default:
			i = j
		}
	}
	return out
}

// pdfLiteral reads a (...) string starting at s[start] and returns its bytes and the end index.
func pdfLiteral(s string, start int) ([]byte, int) {
	var buf []byte
	depth := 0
	i := start
	for i < len(s) {
		c := s[i]
		switch {
		case c == '\\' && i+1 < len(s):
			i++
			switch e := s[i]; e {
			case 'n':
				buf = append(buf, '\n')
			case 'r':
				buf = append(buf, '\r')
			case 't':
				buf = append(buf, '\t')
			case 'b':
				buf = append(buf, '\b')
			case 'f':
				buf = append(buf, '\f')
			case '\r', '\n':
			default:
				if e >= '0' && e <= '7' {
					k := i
					for k < len(s) && k < i+3 && s[k] >= '0' && s[k] <= '7' {
						k++
					}
					v, _ := strconv.ParseUint(s[i:k], 8, 8)
					buf = append(buf, byte(v))
					i = k - 1
				} else {
					buf = append(buf, e)
				}
			}
		case c == '(':
			if depth > 0 {
				buf = append(buf, c)
			}
			depth++
		case c == ')':
			depth--
			if depth == 0 {
				return buf, i + 1
			}
			buf = append(buf, c)
		default:
			buf = append(buf, c)
		}
		i++
	}
	return buf, i
}

// decodePDFText decodes UTF-16BE (with BOM), UTF-8 (with BOM) or PDFDocEncoding (~Latin-1).
func decodePDFText(b []byte) string {
	switch {
	case len(b) >= 2 && b[0] == 0xFE && b[1] == 0xFF:
		u := make([]uint16, 0, len(b)/2)
		for i := 2; i+1 < len(b); i += 2 {
			u = append(u, binary.BigEndian.Uint16(b[i:]))
		}
		return string(utf16.Decode(u))
	case len(b) >= 3 && b[0] == 0xEF && b[1] == 0xBB && b[2] == 0xBF:
		return string(b[3:])
	}
	r := make([]rune, len(b))
	for i, c := range b {
		r[i] = rune(c)
	}
	return string(r)
}

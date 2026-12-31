package narration

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"unicode"
)

// PrimaryLang is "de" of "de-AT".
func PrimaryLang(tag string) string {
	p, _, _ := strings.Cut(strings.ReplaceAll(tag, "_", "-"), "-")
	return strings.ToLower(p)
}

// Trim removes surrounding white space the way String.prototype.trim does in the browser, so that both
// sides compute the same key.
func Trim(text string) string {
	return strings.TrimFunc(text, func(r rune) bool { return r == '\uFEFF' || (r != '\u0085' && unicode.IsSpace(r)) })
}

// Key names a sentence of a book; the web app computes the same.
func Key(lang, text string) string {
	sum := sha256.Sum256([]byte(PrimaryLang(lang) + "\n" + Trim(text)))
	return hex.EncodeToString(sum[:16])
}

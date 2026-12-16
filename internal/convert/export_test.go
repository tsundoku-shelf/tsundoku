package convert

import "testing"

// SetPDFLimits lowers the PDF render limits for one test.
func SetPDFLimits(t *testing.T, pages int, bytes int64) {
	t.Helper()
	oldP, oldB := maxPDFPages, maxPDFBytes
	maxPDFPages, maxPDFBytes = pages, bytes
	t.Cleanup(func() { maxPDFPages, maxPDFBytes = oldP, oldB })
}

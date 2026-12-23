package server

import (
	"errors"
	"fmt"
	"io"
	"net/http"
)

// readImageUpload reads the "file" part of a multipart upload of at most maxBytes (a whole number of MB). If there
// is none or it is too large, it answers the request and returns false.
func readImageUpload(w http.ResponseWriter, r *http.Request, maxBytes int) ([]byte, bool) {
	tooLargeMsg := fmt.Sprintf("the image is larger than %d MB", maxBytes>>20)
	r.Body = http.MaxBytesReader(w, r.Body, int64(maxBytes)+(64<<10))
	mr, err := r.MultipartReader()
	if err != nil {
		writeError(w, http.StatusBadRequest, "expected a multipart upload")
		return nil, false
	}
	var data []byte
	for {
		part, err := mr.NextPart()
		if err != nil {
			if tooLarge(err) {
				writeError(w, http.StatusRequestEntityTooLarge, tooLargeMsg)
				return nil, false
			}
			break
		}
		if part.FormName() != "file" {
			continue
		}
		data, err = io.ReadAll(io.LimitReader(part, int64(maxBytes)+1))
		if err != nil {
			if tooLarge(err) {
				writeError(w, http.StatusRequestEntityTooLarge, tooLargeMsg)
				return nil, false
			}
			writeError(w, http.StatusBadRequest, "invalid upload")
			return nil, false
		}
		break
	}
	if data == nil {
		writeError(w, http.StatusBadRequest, `the upload needs a "file" part`)
		return nil, false
	}
	if len(data) > maxBytes {
		writeError(w, http.StatusRequestEntityTooLarge, tooLargeMsg)
		return nil, false
	}
	return data, true
}

func tooLarge(err error) bool {
	var mb *http.MaxBytesError
	return errors.As(err, &mb)
}

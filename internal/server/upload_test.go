package server

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type uploadPart struct {
	field string
	size  int
}

// uploadBody builds a multipart body of zero-filled parts, which are no image of any kind.
func uploadBody(parts ...uploadPart) (body []byte, contentType string) {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for _, p := range parts {
		fw, _ := mw.CreateFormFile(p.field, "x.bin")
		_, _ = fw.Write(make([]byte, p.size))
	}
	_ = mw.Close()
	return buf.Bytes(), mw.FormDataContentType()
}

// checkUploadRejects pins the answers both image uploads give to a bad request.
func checkUploadRejects(t *testing.T, limit int, tooLargeText string, wrongType int, wrongTypeText string,
	post func(body []byte, contentType string) *httptest.ResponseRecorder) {
	t.Helper()
	tooLargeBody := `{"error":"` + tooLargeText + `"}`
	needsFile := `{"error":"the upload needs a \"file\" part"}`
	wrong := `{"error":"` + wrongTypeText + `"}`

	whole, ct := uploadBody(uploadPart{"file", 100})
	tests := []struct {
		name  string
		parts []uploadPart
		body  []byte // instead of parts
		ct    string
		code  int
		want  string
	}{
		{name: "not multipart", body: []byte("x"), ct: "application/json", code: http.StatusBadRequest, want: `{"error":"expected a multipart upload"}`},
		{name: "no parts", parts: []uploadPart{}, code: http.StatusBadRequest, want: needsFile},
		{name: "another field", parts: []uploadPart{{"other", 100}}, code: http.StatusBadRequest, want: needsFile},
		{name: "broken before the part", body: []byte("garbage"), ct: ct, code: http.StatusBadRequest, want: needsFile},
		{name: "cut off inside the file", body: whole[:len(whole)-90], ct: ct, code: http.StatusBadRequest, want: `{"error":"invalid upload"}`},
		{name: "file at the limit", parts: []uploadPart{{"file", limit}}, code: wrongType, want: wrong},
		{name: "file over the limit", parts: []uploadPart{{"file", limit + 1}}, code: http.StatusRequestEntityTooLarge, want: tooLargeBody},
		{name: "body over the limit before the file", parts: []uploadPart{{"other", limit + 100<<10}, {"file", 100}},
			code: http.StatusRequestEntityTooLarge, want: tooLargeBody},
		{name: "not an image", parts: []uploadPart{{"other", 10}, {"file", 100}}, code: wrongType, want: wrong},
	}
	for _, tt := range tests {
		body, contentType := tt.body, tt.ct
		if tt.parts != nil {
			body, contentType = uploadBody(tt.parts...)
		}
		rec := post(body, contentType)
		if rec.Code != tt.code || strings.TrimSpace(rec.Body.String()) != tt.want {
			t.Errorf("%s: %d %s, want %d %s", tt.name, rec.Code, rec.Body, tt.code, tt.want)
		}
	}
}

func TestAvatarUploadAnswers(t *testing.T) {
	c := newTestServer(t).admin()
	checkUploadRejects(t, avatarMaxBytes, "the image is larger than 5 MB", http.StatusBadRequest, "the file must be a PNG, JPEG or WebP image",
		func(body []byte, contentType string) *httptest.ResponseRecorder {
			c.header.Set("Content-Type", contentType)
			return c.do("POST", "/api/v1/auth/me/avatar", string(body))
		})
}

func TestPortraitUploadAnswers(t *testing.T) {
	e := newSearchEnv(t)
	e.librarian()
	checkUploadRejects(t, portraitMaxBytes, "the image is larger than 8 MB", http.StatusUnsupportedMediaType,
		"the file is not a JPEG, PNG or WebP image",
		func(body []byte, contentType string) *httptest.ResponseRecorder {
			req := httptest.NewRequest("POST", "/authors/1/portrait", bytes.NewReader(body))
			req.Header.Set("Content-Type", contentType)
			req.Header.Set("X-Test-User", "librarian")
			rec := httptest.NewRecorder()
			e.h.ServeHTTP(rec, req)
			return rec
		})
}

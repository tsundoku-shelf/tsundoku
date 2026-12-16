package server

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func multipartBody(t *testing.T, field string, data []byte) (string, string) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile(field, "avatar")
	if err != nil {
		t.Fatal(err)
	}
	fw.Write(data)
	mw.Close()
	return buf.String(), mw.FormDataContentType()
}

func uploadAvatar(c *client, field string, data []byte) (int, string) {
	c.ts.t.Helper()
	body, ct := multipartBody(c.ts.t, field, data)
	c.header.Set("Content-Type", ct)
	defer c.header.Del("Content-Type")
	rec := c.do("POST", "/api/v1/auth/me/avatar", body)
	return rec.Code, rec.Body.String()
}

func testImage(w, h int) image.Image {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.NRGBA{R: uint8(x), G: uint8(y), B: 120, A: 255})
		}
	}
	return img
}

func encode(t *testing.T, f func(*bytes.Buffer, image.Image) error, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := f(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

type avatarUser struct {
	ID      int64  `json:"id"`
	Avatar  string `json:"avatar"`
	Version int64  `json:"avatar_version"`
}

func meAvatar(t *testing.T, c *client) avatarUser {
	t.Helper()
	var out struct {
		User avatarUser `json:"user"`
	}
	if err := json.Unmarshal(c.mustDo("GET", "/api/v1/auth/me", "", 200).Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out.User
}

func TestAvatarMotifValidation(t *testing.T) {
	ts := newTestServer(t)
	c := ts.admin()
	if u := meAvatar(t, c); u.Avatar != "" || u.Version != 0 {
		t.Fatalf("default: %+v", u)
	}
	for _, ok := range []string{"m1", "m9", "m10", "m11", ""} {
		c.mustDo("PATCH", "/api/v1/auth/me", `{"avatar":`+strconv.Quote(ok)+`}`, 200)
		if got := meAvatar(t, c).Avatar; got != ok {
			t.Errorf("avatar %q: got %q", ok, got)
		}
	}
	for _, bad := range []string{"m0", "m12", "m01", "upload", "M1", "m1 ", "x", "../m1"} {
		c.mustDo("PATCH", "/api/v1/auth/me", `{"avatar":`+strconv.Quote(bad)+`}`, http.StatusBadRequest)
	}
	// Patching something else leaves the avatar alone.
	c.mustDo("PATCH", "/api/v1/auth/me", `{"avatar":"m3"}`, 200)
	c.mustDo("PATCH", "/api/v1/auth/me", `{"theme":"tusche"}`, 200)
	if got := meAvatar(t, c).Avatar; got != "m3" {
		t.Errorf("avatar after theme change: %q", got)
	}
}

func TestAvatarUploadAndServe(t *testing.T) {
	ts := newTestServer(t)
	c := ts.admin()
	me := meAvatar(t, c)
	url := "/api/v1/users/" + strconv.FormatInt(me.ID, 10) + "/avatar"
	c.mustDo("GET", url, "", http.StatusNotFound)

	cases := map[string][]byte{
		"png":  encode(t, func(b *bytes.Buffer, i image.Image) error { return png.Encode(b, i) }, testImage(400, 300)),
		"jpeg": encode(t, func(b *bytes.Buffer, i image.Image) error { return jpeg.Encode(b, i, nil) }, testImage(120, 300)),
	}
	version := me.Version
	for name, data := range cases {
		if code, body := uploadAvatar(c, "file", data); code != 200 {
			t.Fatalf("%s upload: %d %s", name, code, body)
		}
		u := meAvatar(t, c)
		if u.Avatar != "upload" || u.Version <= version {
			t.Fatalf("%s: %+v (was version %d)", name, u, version)
		}
		version = u.Version
		rec := c.mustDo("GET", url, "", 200)
		h := rec.Header()
		if h.Get("Content-Type") != "image/png" || h.Get("X-Content-Type-Options") != "nosniff" ||
			h.Get("Cache-Control") != "private, max-age=31536000, immutable" {
			t.Errorf("%s headers: %v", name, h)
		}
		img, err := png.Decode(rec.Body)
		if err != nil || img.Bounds().Dx() != 256 || img.Bounds().Dy() != 256 {
			t.Fatalf("%s: served image %v %v", name, img, err)
		}
	}
	file := filepath.Join(ts.data, "avatars", strconv.FormatInt(me.ID, 10)+".png")
	if st, err := os.Stat(file); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("stored file: %v %v", st, err)
	}
	if left, _ := filepath.Glob(filepath.Join(ts.data, "avatars", ".upload-*")); len(left) != 0 {
		t.Errorf("temp files left: %v", left)
	}

	// Another signed-in user may fetch it, an anonymous visitor may not.
	c.mustDo("POST", "/api/v1/users", `{"current_password":"correct horse battery","username":"kid","password":"kid password long","role":"reader"}`, http.StatusCreated)
	ts.login("kid", "kid password long").mustDo("GET", url, "", 200)
	ts.client().mustDo("GET", url, "", http.StatusUnauthorized)

	// Choosing a motif removes the file.
	c.mustDo("PATCH", "/api/v1/auth/me", `{"avatar":"m2"}`, 200)
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Errorf("file should be gone: %v", err)
	}
	c.mustDo("GET", url, "", http.StatusNotFound)
}

func TestAvatarUploadRejects(t *testing.T) {
	ts := newTestServer(t)
	c := ts.admin()
	if code, _ := uploadAvatar(c, "file", []byte("<?php echo 1; ?>")); code != http.StatusBadRequest {
		t.Errorf("text file: %d", code)
	}
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"><script>alert(1)</script></svg>`)
	if code, _ := uploadAvatar(c, "file", svg); code != http.StatusBadRequest {
		t.Errorf("svg: %d", code)
	}
	gif := []byte("GIF89a\x01\x00\x01\x00\x80\x00\x00\x00\x00\x00\xff\xff\xff!\xf9\x04\x01\x00\x00\x00\x00,\x00\x00\x00\x00\x01\x00\x01\x00\x00\x02\x02D\x01\x00;")
	if code, _ := uploadAvatar(c, "file", gif); code != http.StatusBadRequest {
		t.Errorf("gif: %d", code)
	}
	good := encode(t, func(b *bytes.Buffer, i image.Image) error { return png.Encode(b, i) }, testImage(8, 8))
	if code, _ := uploadAvatar(c, "other", good); code != http.StatusBadRequest {
		t.Errorf("wrong field: %d", code)
	}
	// Not multipart at all.
	c.mustDo("POST", "/api/v1/auth/me/avatar", string(good), http.StatusBadRequest)
	// Too large: a valid PNG header followed by padding over the limit.
	big := append(append([]byte{}, good...), bytes.Repeat([]byte{0}, 6<<20)...)
	if code, _ := uploadAvatar(c, "file", big); code != http.StatusRequestEntityTooLarge {
		t.Errorf("oversized: %d", code)
	}
	huge := strings.Repeat("x", 7<<20)
	if code, _ := uploadAvatar(c, "file", []byte(huge)); code != http.StatusRequestEntityTooLarge {
		t.Errorf("oversized text: %d", code)
	}
	if u := meAvatar(t, c); u.Avatar != "" {
		t.Errorf("avatar changed by failed uploads: %+v", u)
	}
	// Signed-out visitors cannot upload.
	body, ct := multipartBody(t, "file", good)
	anon := ts.client()
	anon.header.Set("Content-Type", ct)
	if rec := anon.do("POST", "/api/v1/auth/me/avatar", body); rec.Code != http.StatusUnauthorized {
		t.Errorf("anonymous: %d", rec.Code)
	}
}

func TestDeleteUserRemovesAvatar(t *testing.T) {
	ts := newTestServer(t)
	c := ts.admin()
	rec := c.mustDo("POST", "/api/v1/users", `{"current_password":"correct horse battery","username":"kid","password":"kid password long","role":"reader"}`, http.StatusCreated)
	var u avatarUser
	if err := json.Unmarshal(rec.Body.Bytes(), &u); err != nil {
		t.Fatal(err)
	}
	kid := ts.login("kid", "kid password long")
	good := encode(t, func(b *bytes.Buffer, i image.Image) error { return png.Encode(b, i) }, testImage(8, 8))
	if code, body := uploadAvatar(kid, "file", good); code != 200 {
		t.Fatalf("upload: %d %s", code, body)
	}
	file := filepath.Join(ts.data, "avatars", strconv.FormatInt(u.ID, 10)+".png")
	if _, err := os.Stat(file); err != nil {
		t.Fatal(err)
	}
	c.mustDo("DELETE", "/api/v1/users/"+strconv.FormatInt(u.ID, 10), "", http.StatusNoContent)
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Errorf("avatar file should be gone: %v", err)
	}
}

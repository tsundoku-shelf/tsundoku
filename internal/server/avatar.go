package server

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"

	_ "image/jpeg" // registers the decoder
	_ "image/png"  // registers the decoder

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // registers the decoder
)

const (
	avatarMaxBytes = 5 << 20 // size of the uploaded file
	avatarSize     = 256     // edge of the stored square image
	avatarMaxPixel = 40 << 20
)

// motifPattern matches the built-in motifs m1 to m11 (drawn in the web app).
var motifPattern = regexp.MustCompile(`^m([1-9]|1[01])$`)

func avatarPath(dataDir string, id int64) string {
	return filepath.Join(dataDir, "avatars", strconv.FormatInt(id, 10)+".png")
}

// removeAvatarFile deletes an uploaded avatar, if there is one.
func removeAvatarFile(dataDir string, id int64) {
	_ = os.Remove(avatarPath(dataDir, id))
}

// uploadAvatar takes a PNG, JPEG or WebP image (multipart field "file"), crops it to a square and
// stores it as a 256 x 256 PNG. Re-encoding drops all metadata and anything hidden in the file.
func (a *authAPI) uploadAvatar(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, avatarMaxBytes+(64<<10))
	mr, err := r.MultipartReader()
	if err != nil {
		writeError(w, http.StatusBadRequest, "expected a multipart upload")
		return
	}
	var data []byte
	for {
		part, err := mr.NextPart()
		if err != nil {
			if tooLarge(err) {
				writeError(w, http.StatusRequestEntityTooLarge, "the image is larger than 5 MB")
				return
			}
			break
		}
		if part.FormName() != "file" {
			continue
		}
		data, err = io.ReadAll(io.LimitReader(part, avatarMaxBytes+1))
		if err != nil {
			if tooLarge(err) {
				writeError(w, http.StatusRequestEntityTooLarge, "the image is larger than 5 MB")
				return
			}
			writeError(w, http.StatusBadRequest, "invalid upload")
			return
		}
		break
	}
	if data == nil {
		writeError(w, http.StatusBadRequest, `the upload needs a "file" part`)
		return
	}
	if len(data) > avatarMaxBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "the image is larger than 5 MB")
		return
	}
	out, err := renderAvatar(data)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	u := currentUser(r)
	if err := writeAvatarFile(a.dataDir, u.ID, out); err != nil {
		serverError(w, err)
		return
	}
	if err := a.store.SetUploadedAvatar(r.Context(), u.ID); err != nil {
		removeAvatarFile(a.dataDir, u.ID)
		serverError(w, err)
		return
	}
	u, err = a.store.User(r.Context(), u.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": u})
}

func tooLarge(err error) bool {
	var mb *http.MaxBytesError
	return errors.As(err, &mb)
}

// renderAvatar decodes the upload (PNG, JPEG or WebP only), crops the centre square and scales it.
func renderAvatar(data []byte) ([]byte, error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (format != "png" && format != "jpeg" && format != "webp") {
		return nil, errors.New("the file must be a PNG, JPEG or WebP image")
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width*cfg.Height > avatarMaxPixel {
		return nil, errors.New("the image dimensions are not supported")
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, errors.New("the image could not be read")
	}
	b := src.Bounds()
	side := min(b.Dx(), b.Dy())
	x0 := b.Min.X + (b.Dx()-side)/2
	y0 := b.Min.Y + (b.Dy()-side)/2
	crop := image.Rect(x0, y0, x0+side, y0+side)
	dst := image.NewNRGBA(image.Rect(0, 0, avatarSize, avatarSize))
	// Transparent images stay transparent; draw.Src keeps the alpha channel.
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, crop, draw.Src, nil)
	var buf bytes.Buffer
	if err := png.Encode(&buf, dst); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func writeAvatarFile(dataDir string, id int64, data []byte) error {
	dir := filepath.Join(dataDir, "avatars")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".upload-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), avatarPath(dataDir, id))
}

// avatar serves a user's uploaded picture to any signed-in user. The web app adds ?v=<version>,
// so the image can be cached for good.
func (a *authAPI) avatar(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	f, err := os.Open(avatarPath(a.dataDir, id))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeError(w, http.StatusNotFound, "no avatar")
			return
		}
		serverError(w, fmt.Errorf("open avatar: %w", err))
		return
	}
	defer f.Close()
	h := w.Header()
	h.Set("Content-Type", "image/png")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "private, max-age=31536000, immutable")
	_, _ = io.Copy(w, f)
}

package metadata

import (
	"context"
	"database/sql"
	"errors"

	"github.com/tsundoku-shelf/tsundoku/internal/library"
	"github.com/tsundoku-shelf/tsundoku/internal/media"
)

// The series picture (banner) has four sources, best first: an upload (SetBannerImage), a picture file in the series
// folder, a provider (AniList, Kitsu; see job.go) and one cut from a cover (GenerateBanner). Scans and metadata jobs
// only replace a picture by a better source; the functions here are the user's own choices and win over everything.

func bannerError(err error) error {
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return ErrTargetGone
	case errors.Is(err, library.ErrBannerKind), errors.Is(err, library.ErrBannerCover):
		return bad("banner", "%s", err.Error())
	}
	return err
}

// SetBannerImage stores an uploaded image (JPEG, PNG or WebP, at most MaxCoverBytes) as the series picture. In a managed
// library with write-back it is also written as banner.jpg into the series folder.
func (s *Service) SetBannerImage(ctx context.Context, seriesID int64, data []byte) error {
	if len(data) > MaxCoverBytes {
		return bad("banner", "the image is too large (at most %d MiB)", MaxCoverBytes>>20)
	}
	if !IsImage(data) {
		return bad("banner", "the picture must be a JPEG, PNG or WebP image")
	}
	jpg, err := media.ThumbnailAt(data, library.BannerWidth)
	if err != nil {
		return bad("banner", "the image cannot be read")
	}
	err = bannerError(library.SetUploadedBanner(ctx, s.DB, s.DataDir, seriesID, jpg))
	s.refreshFocus(ctx, seriesID)
	return err
}

// refreshFocus works out where the motif of a new series picture is (the shelf crops around it). Failing only costs
// the centred crop, so it is logged, not returned.
func (s *Service) refreshFocus(ctx context.Context, seriesID int64) {
	if _, err := library.RefreshBannerFocus(ctx, s.DB, s.DataDir, seriesID, s.log()); err != nil {
		s.log().Warn("series picture focus failed", "series", seriesID, "err", err)
	}
}

// RemoveBanner removes the series picture; the next source (a file in the folder, a picture made from a cover) takes over
// at once, a provider's picture comes back with the next refresh.
func (s *Service) RemoveBanner(ctx context.Context, seriesID int64) error {
	err := bannerError(library.RemoveBanner(ctx, s.DB, s.DataDir, seriesID, s.log()))
	s.refreshFocus(ctx, seriesID)
	return err
}

// GenerateBanner makes the series picture from the cover of a volume (bookID 0: the first one with a cover).
func (s *Service) GenerateBanner(ctx context.Context, seriesID, bookID int64) error {
	err := bannerError(library.GenerateBanner(ctx, s.DB, s.DataDir, seriesID, bookID))
	s.refreshFocus(ctx, seriesID)
	return err
}

// BannerInfo describes the picture of a series for the editor.
func (s *Service) BannerInfo(ctx context.Context, seriesID int64) (library.BannerInfo, error) {
	b, err := library.LoadBannerInfo(ctx, s.DB, seriesID)
	return b, bannerError(err)
}

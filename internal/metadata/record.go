package metadata

import "context"

// record is what a provider knows about one series or book, as the refresh job and the compare sheet
// use it.
type record struct {
	// Fields are the mergeable values (blurbs cleaned, see Common.fields).
	Fields Fields
	Common *Common
	// Series is the full answer for a series, nil for a book.
	Series *SeriesMetadata
}

// fetchRecord fetches one record through the cached, rate-limited client of the provider. A series is
// asked for in the language of the entry (else the one in ctx, see WithLanguage). The result is nil
// without an error when the provider answered with nothing.
func (s *Service) fetchRecord(ctx context.Context, a Active, info *targetInfo, externalID string) (*record, error) {
	if info.Type == TargetSeries {
		lang := preferredLanguage(ctx, s.DB, info)
		if lang == "" {
			lang = LanguageFrom(ctx)
		}
		md, err := a.Provider.GetSeries(WithLanguage(ctx, lang), externalID)
		if err != nil || md == nil {
			return nil, err
		}
		return &record{Fields: md.Fields(), Common: &md.Common, Series: md}, nil
	}
	md, err := a.Provider.GetBook(ctx, externalID)
	if err != nil || md == nil {
		return nil, err
	}
	return &record{Fields: md.Fields(), Common: &md.Common}, nil
}

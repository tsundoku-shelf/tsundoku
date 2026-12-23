package metadata

import (
	"context"
	"errors"
	"time"
)

// MediaType is the kind of a library; it decides which providers are asked.
type MediaType string

const (
	MediaBook  MediaType = "book"
	MediaManga MediaType = "manga"
	MediaComic MediaType = "comic"
)

// MediaTypes lists all media types.
var MediaTypes = []MediaType{MediaBook, MediaManga, MediaComic}

// Valid reports whether m is a known media type.
func (m MediaType) Valid() bool { return m == MediaBook || m == MediaManga || m == MediaComic }

// Capabilities tell the matcher what a provider can do.
type Capabilities struct {
	SeriesSearch bool `json:"series_search"` // SearchSeries / GetSeries
	BookSearch   bool `json:"book_search"`   // SearchBook / GetBook (single volumes or books)
	ISBNLookup   bool `json:"isbn_lookup"`   // SearchBook honors Query.ISBN
	VolumeCovers bool `json:"volume_covers"` // series metadata lists volumes with their own cover
	// Banner: the provider can name a wide picture for a series (see BannerFinder). Such a provider needs no series or
	// book search; it takes no part in matching.
	Banner bool `json:"banner"`
	// SeriesViaBooks is set by the registry (never by a provider) on a book provider whose
	// SeriesSearch is emulated with its book search; see seriesfallback.go.
	SeriesViaBooks bool `json:"series_via_books"`
	// SeriesCountInDetails: SearchSeries never sets SeriesCount or lists volumes; only GetSeries (the candidate details) does.
	// The web UI loads the details of the top hits to tell series with volumes from those without.
	SeriesCountInDetails bool `json:"series_count_in_details"`
}

// Rate is a token bucket: PerSecond requests on average, bursts up to Burst.
type Rate struct {
	PerSecond float64 `json:"per_second"`
	Burst     int     `json:"burst"`
}

// Info describes a provider.
type Info struct {
	ID                  string
	Name                string
	MediaTypes          []MediaType
	RequiresCredentials bool
	// CredentialFields are the values the admin enters for the provider. Empty means one API key
	// field (see Fields). With several fields the stored credentials are a JSON object that maps
	// each field's Name to its value; use ParseCredentials to read it.
	CredentialFields []CredentialField
	Capabilities     Capabilities
	// Description is one sentence for the admin page (the web UI has translations of its own).
	Description string
	// KeyURL is the page where an API key or token is requested; empty for providers without one.
	KeyURL string
	// Paid says that the key costs money.
	Paid bool
	// DefaultEnabled is the state until an admin changes it. Never set it for providers that need
	// credentials: they stay off until a key is stored.
	DefaultEnabled bool
	// Scraper marks a provider that reads web pages instead of an API. It is off by default, can
	// break when the site changes and may be against the site's terms; the admin page says so.
	Scraper bool
	// SettingFields are the simple options of the provider (a choice from a list) that the admin
	// page renders as selects. The values are stored in the provider's settings.
	SettingFields []SettingField
	// Defaults, which the admin can override in the provider's settings.
	Rate     Rate
	CacheTTL time.Duration
}

// SettingField is an option of a provider with a fixed list of values.
type SettingField struct {
	Name    string          // key in the settings, e.g. "domain"; the web UI translates metadata.setting.<Name>
	Default string          // value used while the setting is unset ("" is allowed if listed)
	Options []SettingOption // at least one
}

// SettingOption is one allowed value of a SettingField.
type SettingOption struct {
	Value string
	Label string // shown as it is; empty means Value (or a translated "default" for the empty value)
}

// Valid reports whether v is one of the options.
func (f SettingField) Valid(v string) bool {
	for _, o := range f.Options {
		if o.Value == v {
			return true
		}
	}
	return false
}

// CredentialField is one input of the credentials form.
type CredentialField struct {
	Name   string // key in the stored JSON object, e.g. "username"
	Label  string // suffix of the translation key metadata.field.<Label> in the web UI
	Secret bool   // shown as a password field
}

// DefaultCredentialFields is the single key field of providers that declare none.
var DefaultCredentialFields = []CredentialField{{Name: "api_key", Label: "api_key", Secret: true}}

// Fields returns the credential fields of the provider, by default one API key.
func (i Info) Fields() []CredentialField {
	if len(i.CredentialFields) == 0 {
		return DefaultCredentialFields
	}
	return i.CredentialFields
}

// Supports reports whether the provider serves the media type.
func (i Info) Supports(m MediaType) bool {
	for _, t := range i.MediaTypes {
		if t == m {
			return true
		}
	}
	return false
}

// Provider is a source of metadata. Implementations do their requests through the Client they get
// from Env, which takes care of rate limits, retries and caching, and must be safe for concurrent use.
//
// A provider that cannot do something (e.g. a manga database has no book search) returns
// ErrUnsupported and says so in its Capabilities.
type Provider interface {
	Info() Info
	// SearchSeries finds series; Query.Title is the series title.
	SearchSeries(ctx context.Context, q Query) ([]Candidate, error)
	GetSeries(ctx context.Context, externalID string) (*SeriesMetadata, error)
	// SearchBook finds single volumes or books. Query.ISBN, if set and supported, is exact.
	SearchBook(ctx context.Context, q Query) ([]Candidate, error)
	GetBook(ctx context.Context, externalID string) (*BookMetadata, error)
}

// Errors providers may return.
var (
	ErrUnsupported = errors.New("metadata: not supported by this provider")
	ErrNotFound    = errors.New("metadata: not found at the provider")
)

// BannerFinder is implemented by providers that know a wide picture (banner) of a series without matching it:
// they look the series up by its titles. The result is a URL, or "" if there is none. It is only asked when the series
// has no better picture (see Service.findBanner).
type BannerFinder interface {
	FindBanner(ctx context.Context, q Query) (string, error)
}

// Env is what a provider factory gets.
type Env struct {
	Client      *Client
	Credentials string         // decrypted API key or token; empty if none is set
	Settings    map[string]any // provider options from the admin
}

// Factory creates a provider from its configuration.
type Factory struct {
	Info Info
	New  func(Env) (Provider, error)
}

// Query is what we know about the thing we look for.
type Query struct {
	MediaType    MediaType `json:"media_type,omitempty"`
	Title        string    `json:"title"`                  // series title for SearchSeries, volume title for SearchBook
	AltTitles    []string  `json:"alt_titles,omitempty"`   // other titles of the series, where known (series only)
	SeriesTitle  string    `json:"series_title,omitempty"` // SearchBook: the series the volume belongs to, if any
	Authors      []string  `json:"authors,omitempty"`
	Year         int       `json:"year,omitempty"`
	ISBN         string    `json:"isbn,omitempty"`     // normalized ISBN-13 if known
	Language     string    `json:"language,omitempty"` // ISO 639-1, e.g. "de"
	VolumeNumber *float64  `json:"volume_number,omitempty"`
	// What the library already knows, used to judge candidates (not sent to providers).
	LocalVolumes  int      `json:"local_volumes,omitempty"`  // volumes in the library (of the series)
	HighestVolume float64  `json:"highest_volume,omitempty"` // highest volume number in the library
	Publisher     string   `json:"publisher,omitempty"`
	ISBNs         []string `json:"isbns,omitempty"` // ISBNs of the volumes the library has (series queries)
	// AuthorAliases are the other spellings and pen names of the Authors, by author name.
	AuthorAliases map[string][]string `json:"author_aliases,omitempty"`
	// ExternalID is the provider's own ID of the entry the series is matched with, set only for BannerLister (the
	// provider then lists the pictures of that entry first).
	ExternalID string `json:"external_id,omitempty"`
}

// Candidate is a search result.
type Candidate struct {
	Provider   string   `json:"provider"`
	ExternalID string   `json:"external_id"`
	Title      string   `json:"title"`
	AltTitles  []string `json:"alt_titles,omitempty"`
	Authors    []string `json:"authors,omitempty"`
	Year       int      `json:"year,omitempty"`
	ISBNs      []string `json:"isbns,omitempty"`
	CoverURL   string   `json:"cover_url,omitempty"`
	Summary    string   `json:"summary,omitempty"` // a short excerpt is enough
	URL        string   `json:"url,omitempty"`     // page of the entry at the provider
	// Optional details, filled where the provider's search answer has them already.
	Publisher string `json:"publisher,omitempty"`
	Language  string `json:"language,omitempty"` // ISO 639-1 where known
	Pages     int    `json:"pages,omitempty"`
	Format    string `json:"format,omitempty"` // Hardcover, Paperback, E-Book, Audiobook, Manga, ...
	Series    string `json:"series,omitempty"` // series a book belongs to
	// SeriesIndex is the position of a book within Series.
	SeriesIndex *float64 `json:"series_index,omitempty"`
	// SeriesCount is the number of volumes: of the series itself for series candidates, of the series
	// a book belongs to for book candidates. Zero when the provider does not say.
	SeriesCount int `json:"series_count,omitempty"`
	// Status of a series candidate (ongoing, ended, hiatus, cancelled), empty when unknown.
	Status string `json:"status,omitempty"`
	// Volumes lists the volumes of a series candidate; only filled by Service.CandidateDetails.
	Volumes []CandidateVolume `json:"volumes,omitempty"`
	// FromBook marks a series candidate that is a single book without series name (series search
	// through book search); Score rates it lower.
	FromBook bool `json:"from_book,omitempty"`
	// SummaryKind says what Summary is (SummaryPlot, SummaryBlurb); empty when the provider does not say.
	SummaryKind string `json:"summary_kind,omitempty"`
	// Score is set by the matcher, 0..1: how well the evidence says this is the entry looked for.
	Score float64 `json:"score"`
	// Completeness is how much the record says about itself, 0..1; set by the matcher.
	Completeness float64 `json:"completeness"`
	// Rank orders the hits: Score plus up to 0.05 for a complete record. Set by the matcher.
	Rank float64 `json:"rank,omitempty"`
	// Reasons list what the matcher found out per signal; set by the matcher.
	Reasons []MatchReason `json:"reasons,omitempty"`
}

// CandidateVolume is one volume of a series candidate.
type CandidateVolume struct {
	Number float64 `json:"number"`
	Title  string  `json:"title,omitempty"`
	Year   int     `json:"year,omitempty"`
}

// Roles of a Person.
const (
	RoleAuthor      = "author"
	RoleWriter      = "writer"
	RoleArtist      = "artist"
	RolePenciller   = "penciller"
	RoleInker       = "inker"
	RoleColorist    = "colorist"
	RoleLetterer    = "letterer"
	RoleCoverArtist = "cover_artist"
	RoleEditor      = "editor"
	RoleTranslator  = "translator"
	// Illustrator and Narrator come from EPUB files (MARC codes ill and nrt).
	RoleIllustrator = "illustrator"
	RoleNarrator    = "narrator"
)

// Person is an author with a role.
type Person struct {
	Name string `json:"name"`
	Role string `json:"role"`
}

// Link points to the entry on another site.
type Link struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// Series status values.
const (
	StatusOngoing   = "ongoing"
	StatusEnded     = "ended"
	StatusHiatus    = "hiatus"
	StatusCancelled = "cancelled"
)

// Kinds of a summary.
const (
	SummaryPlot  = "plot"  // what happens in the story (Wikipedia)
	SummaryBlurb = "blurb" // text about the book: back cover, shop description
)

// Common is what series and single volumes share. Empty means unknown.
type Common struct {
	ExternalID    string
	Title         string
	SortTitle     string
	OriginalTitle string // title in the original language and script
	AltTitles     []string
	Summary       string
	// SummaryKind says what Summary is: SummaryPlot for a summary of the story, SummaryBlurb (or empty)
	// for the publisher's or shop's text about the book. See CleanBlurb and Merge.
	SummaryKind string
	Publisher   string
	ReleaseDate string // YYYY, YYYY-MM or YYYY-MM-DD
	Year        int
	Language    string // ISO 639-1
	Genres      []string
	Tags        []string
	AgeRating   string
	Authors     []Person
	CoverURLs   []string // best first
	Links       []Link
	// ExternalIDs are IDs of the same work at other services, e.g. {"mal": "13"}; stored as provider IDs.
	ExternalIDs map[string]string
}

// SeriesMetadata describes a series (manga, comic series, book series).
type SeriesMetadata struct {
	Common
	Status       string // ongoing, ended, hiatus, cancelled
	TotalVolumes int
	// BannerURL is a wide picture of the series (AniList bannerImage), shown behind the series page header. Optional.
	BannerURL string
	Volumes   []VolumeMetadata // per-volume details where the provider has them
}

// VolumeMetadata is a volume listed inside SeriesMetadata.
type VolumeMetadata struct {
	Number      float64
	Title       string
	ISBN        string
	ReleaseDate string
	PageCount   int
	CoverURL    string
	// Language is the ISO 639-1 code of the volume, if the provider knows it.
	Language string
	// Authors are the names of the authors of this volume, if the provider knows them. They may differ
	// from the author of the series.
	Authors []string
}

// BookMetadata describes a single book or volume.
type BookMetadata struct {
	Common
	ISBN        string
	PageCount   int
	SeriesName  string
	SeriesIndex *float64 // volume number within the series
}

// FillFrom copies the details of a parsed book (publisher, language, pages, series) into the candidate.
func (c *Candidate) FillFrom(b *BookMetadata) {
	c.Publisher, c.Language, c.Pages = b.Publisher, b.Language, b.PageCount
	c.Series, c.SeriesIndex = b.SeriesName, b.SeriesIndex
}

// BannerHit is one wide picture a BannerLister offers.
type BannerHit struct {
	ExternalID string // the entry at the provider
	Title      string
	URL        string // the picture
	// Matched marks a picture of (or reached from) the entry named by Query.ExternalID.
	Matched bool
}

// BannerLister is implemented by providers that can list the wide pictures of the entries matching a title, for the
// manual choice in the series editor (BannerFinder only returns the one best fit).
type BannerLister interface {
	ListBanners(ctx context.Context, q Query) ([]BannerHit, error)
}

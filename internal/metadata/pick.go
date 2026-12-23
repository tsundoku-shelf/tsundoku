package metadata

import (
	"context"
	"database/sql"
	"slices"
	"strings"

	"github.com/tsundoku-shelf/tsundoku/internal/db"
)

// This file is the field-by-field take-over of provider values: the proposal of one provider record,
// and Apply, which writes the fields a person chose (kind "pick") and records the ones they declined
// (kind "keep"), so that later refreshes leave both alone.

// Modes of a TakeField.
const (
	ModeReplace = "replace" // the default
	ModeAdd     = "add"     // lists only: the union of the current and the new entries
)

// Proposal is one provider record, built the way the refresh job builds the Source of a provider.
type Proposal struct {
	Provider     string
	ProviderName string
	ExternalID   string
	Fields       Fields
}

// SummaryKind is SummaryPlot or SummaryBlurb for a record with a summary, else "".
func (p *Proposal) SummaryKind() string {
	if p.Fields.Summary == "" {
		return ""
	}
	return p.Fields.SummaryKind
}

// Pickable lists the fields that can be taken from a provider or kept: the editable ones that providers
// deliver (not the reading direction, and not the volume number, which is about the file).
func Pickable(t TargetType) []Field {
	return slices.DeleteFunc(EditableFields(t), func(f Field) bool { return f == FieldReadingDirection || f == FieldNumber })
}

// Proposal fetches the record of a provider for an entry (through the cached, rate-limited client, so
// fetching it again is cheap).
func (s *Service) Proposal(ctx context.Context, t Target, provider, externalID string) (*Proposal, error) {
	externalID = strings.TrimSpace(externalID)
	if externalID == "" || len(externalID) > 200 {
		return nil, bad("id", "id is required")
	}
	info, err := loadInfo(ctx, s.DB, t)
	if err != nil {
		return nil, err
	}
	a, err := s.activeProvider(ctx, info, provider)
	if err != nil {
		return nil, err
	}
	return s.proposal(ctx, a, info, externalID)
}

func (s *Service) proposal(ctx context.Context, a Active, info *targetInfo, externalID string) (*Proposal, error) {
	rec, err := s.fetchRecord(ctx, a, info, externalID)
	if err != nil {
		return nil, s.detailsError(a, err)
	}
	if rec == nil {
		return nil, ErrNotFound
	}
	return &Proposal{Provider: a.Info.ID, ProviderName: a.Info.Name, ExternalID: externalID, Fields: rec.Fields}, nil
}

// FieldValue returns the value of a field in the shape the API uses (string, int, []string, []Person,
// the cover URL), or nil if the field is empty.
func FieldValue(f *Fields, field Field) any {
	if f.IsEmpty(field) {
		return nil
	}
	switch field {
	case FieldTitle:
		return f.Title
	case FieldSortTitle:
		return f.SortTitle
	case FieldOriginalTitle:
		return f.OriginalTitle
	case FieldAltTitles:
		return slices.Clone(f.AltTitles)
	case FieldSummary:
		return f.Summary
	case FieldPublisher:
		return f.Publisher
	case FieldReleaseDate:
		return f.ReleaseDate
	case FieldYear:
		return f.Year
	case FieldLanguage:
		return f.Language
	case FieldGenres:
		return slices.Clone(f.Genres)
	case FieldTags:
		return slices.Clone(f.Tags)
	case FieldAgeRating:
		return f.AgeRating
	case FieldStatus:
		return f.Status
	case FieldTotalVolumes:
		return f.TotalVolumes
	case FieldAuthors:
		return slices.Clone(f.Authors)
	case FieldCover:
		return f.Cover
	case FieldISBN:
		return f.ISBN
	case FieldNumber:
		return *f.Number
	}
	return nil
}

// TakeField is a field to take from a provider record.
type TakeField struct {
	Field Field `json:"field"`
	// Mode is ModeReplace (default) or ModeAdd (lists).
	Mode string `json:"mode,omitempty"`
}

// ApplyRequest says what to take from one provider record and what to keep.
type ApplyRequest struct {
	Provider   string      `json:"provider"`
	ExternalID string      `json:"external_id"`
	Take       []TakeField `json:"take"`
	Keep       []Field     `json:"keep"`
	// Match also records the record as the confirmed match of the entry and queues a refresh.
	Match bool `json:"match"`
}

// LockedError is a take of fields that are locked.
type LockedError struct{ Fields []Field }

func (e *LockedError) Error() string {
	names := make([]string, len(e.Fields))
	for i, f := range e.Fields {
		names[i] = string(f)
	}
	return "locked fields cannot be changed: " + strings.Join(names, ", ")
}

func isListField(f Field) bool {
	return f == FieldGenres || f == FieldTags || f == FieldAltTitles || f == FieldAuthors
}

// clean validates the request and normalizes the field names.
func (r *ApplyRequest) clean(t TargetType) error {
	allowed := Pickable(t)
	if len(r.Take) == 0 && len(r.Keep) == 0 {
		return bad("take", "nothing to take or keep")
	}
	seen := map[Field]bool{}
	for i := range r.Take {
		tf := &r.Take[i]
		tf.Field = NormalizeField(string(tf.Field))
		if !slices.Contains(allowed, tf.Field) && tf.Field != FieldCover {
			return bad("take", "unknown field %q", tf.Field)
		}
		if seen[tf.Field] {
			return bad("take", "field %q appears twice", tf.Field)
		}
		seen[tf.Field] = true
		switch tf.Mode = strings.ToLower(strings.TrimSpace(tf.Mode)); tf.Mode {
		case "", ModeReplace:
			tf.Mode = ModeReplace
		case ModeAdd:
			if !isListField(tf.Field) {
				return bad("take", "%q is not a list", tf.Field)
			}
		default:
			return bad("take", "mode must be %q or %q", ModeReplace, ModeAdd)
		}
	}
	for i, f := range r.Keep {
		f = NormalizeField(string(f))
		r.Keep[i] = f
		if !slices.Contains(allowed, f) && f != FieldCover {
			return bad("keep", "unknown field %q", f)
		}
		if seen[f] {
			return bad("keep", "field %q is taken or listed twice", f)
		}
		seen[f] = true
	}
	return nil
}

// Apply takes the chosen fields from a provider record (kind "pick": providers never overwrite them),
// and records the declined ones as kept. Everything is written in one transaction; nothing is written if
// a taken field is locked (LockedError). With Match the record also becomes the confirmed match of the
// entry, like Resolve with ActionSet does, and a refresh is queued.
func (s *Service) Apply(ctx context.Context, t Target, req ApplyRequest) error {
	if err := req.clean(t.Type); err != nil {
		return err
	}
	req.ExternalID = strings.TrimSpace(req.ExternalID)
	if req.ExternalID == "" || len(req.ExternalID) > 200 {
		return bad("external_id", "external_id is required")
	}
	info, err := loadInfo(ctx, s.DB, t)
	if err != nil {
		return err
	}
	st, err := loadState(ctx, s.DB, t)
	if err != nil {
		return err
	}
	if err := lockedTake(&st, req.Take); err != nil {
		return err
	}
	a, err := s.activeProvider(ctx, info, req.Provider)
	if err != nil {
		return err
	}
	p, err := s.proposal(ctx, a, info, req.ExternalID)
	if err != nil {
		return err
	}
	var cover *preparedCover
	for _, tf := range req.Take {
		if p.Fields.IsEmpty(tf.Field) {
			return bad("take", "%s has no value for %q", a.Info.Name, tf.Field)
		}
		if tf.Field == FieldCover {
			s.images.init(s)
			data, err := s.images.fetch(ctx, a.Provider, p.Fields.Cover)
			if err != nil {
				return err
			}
			if cover, err = prepareCover(t, data); err != nil {
				return err
			}
		}
	}
	changed := false
	if err := db.InTx(ctx, s.DB, func(tx *sql.Tx) (err error) {
		changed, err = s.apply(ctx, tx, t, &req, p, cover)
		return err
	}); err != nil {
		return err
	}
	if changed {
		s.queueWriteback(ctx, t)
	}
	if req.Match {
		if _, err := s.Resolve(ctx, t, req.Provider, ActionSet, req.ExternalID); err != nil {
			return err
		}
	}
	return nil
}

func lockedTake(st *entryState, take []TakeField) error {
	var locked []Field
	for _, tf := range take {
		if st.Locked[tf.Field] {
			locked = append(locked, tf.Field)
		}
	}
	if len(locked) > 0 {
		return &LockedError{Fields: locked}
	}
	return nil
}

// apply writes a request in a transaction; it reports whether something that goes into files changed.
func (s *Service) apply(ctx context.Context, tx *sql.Tx, t Target, req *ApplyRequest, p *Proposal, cover *preparedCover) (bool, error) {
	// The first statement of a transaction is a write, see process.
	res, err := tx.ExecContext(ctx, `UPDATE `+tableOf(t.Type)+` SET id = id WHERE id = ?`, t.ID)
	if err != nil {
		return false, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return false, ErrTargetGone
	}
	st, err := loadState(ctx, tx, t)
	if err != nil {
		return false, err
	}
	if err := lockedTake(&st, req.Take); err != nil {
		return false, err
	}
	merged := st.Current
	var changed []Field
	for _, tf := range req.Take {
		if tf.Field == FieldCover {
			continue
		}
		src := p.Fields
		if tf.Mode == ModeAdd {
			unionList(&src, &st.Current, tf.Field)
		}
		if !st.Current.Equal(&src, tf.Field) {
			merged.set(tf.Field, &src)
			changed = append(changed, tf.Field)
		}
	}
	if len(changed) > 0 {
		if err := s.write(ctx, tx, &entry{Target: t}, MergeResult{Values: merged, Changed: changed}, nil); err != nil {
			return false, err
		}
	}
	for _, tf := range req.Take {
		if tf.Field == FieldCover {
			if err := s.storeCover(ctx, tx, t, cover, p.Provider, KindPick); err != nil {
				return false, err
			}
			changed = append(changed, FieldCover)
			continue
		}
		if err := markSource(ctx, tx, t, tf.Field, p.Provider, KindPick); err != nil {
			return false, err
		}
	}
	for _, f := range req.Keep {
		owner, ok := keepOwner(&st, f)
		if !ok {
			continue
		}
		if err := markSource(ctx, tx, t, f, owner, KindKeep); err != nil {
			return false, err
		}
	}
	return len(changed) > 0, nil
}

// keepOwner tells whether declining a provider value for a field needs a "keep" row, and which owner it
// records. A value from the files, series.nfo or a manual edit is local already, a decision already
// made (pick, keep) stays as it is; a value of a provider is kept with its owner, an empty field stays
// empty.
func keepOwner(st *entryState, f Field) (string, bool) {
	if k := st.Kinds[f]; k == KindPick || k == KindKeep {
		return "", false
	}
	if st.Current.IsEmpty(f) {
		return "", true
	}
	if o, ok := st.Owners[f]; ok {
		return o, true
	}
	return "", false
}

// unionList sets the list field of dst to the entries of cur followed by those of dst that cur does not
// have (case-insensitive; people by name).
func unionList(dst, cur *Fields, f Field) {
	switch f {
	case FieldGenres:
		dst.Genres = cleanList(append(slices.Clone(cur.Genres), dst.Genres...))
	case FieldTags:
		dst.Tags = cleanList(append(slices.Clone(cur.Tags), dst.Tags...))
	case FieldAltTitles:
		dst.AltTitles = cleanList(append(slices.Clone(cur.AltTitles), dst.AltTitles...))
	case FieldAuthors:
		out := slices.Clone(cur.Authors)
		seen := map[string]bool{}
		for _, a := range out {
			seen[strings.ToLower(a.Name)] = true
		}
		for _, a := range dst.Authors {
			if k := strings.ToLower(a.Name); !seen[k] {
				seen[k] = true
				out = append(out, a)
			}
		}
		dst.Authors = out
	}
}

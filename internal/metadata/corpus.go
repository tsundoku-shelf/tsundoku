package metadata

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

// The match corpus is a set of decided matches that can be replayed offline: the query the matcher
// would build today, the candidates the providers returned when the match was decided, and what a
// person said about them. It is exported by an admin (see Service.ExportCorpus) and read by the
// test in corpus_test.go (testdata/match-corpus/*.json) to measure changes to the scoring.

// CorpusVersion is the format of Corpus.
const CorpusVersion = 1

// Corpus is the file format of the match corpus.
type Corpus struct {
	Version int          `json:"version"`
	Cases   []CorpusCase `json:"cases"`
}

// CorpusCase is one decided match.
type CorpusCase struct {
	Name     string     `json:"name"`
	Note     string     `json:"note,omitempty"`
	Target   TargetType `json:"target,omitempty"` // series or book
	Provider string     `json:"provider,omitempty"`
	Query    Query      `json:"query"`
	// Candidates as the provider returned them (what the matcher stored with the match). Scores in
	// them are ignored; the replay scores them again.
	Candidates []Candidate `json:"candidates"`
	Label      CorpusLabel `json:"label"`
	// Expect, if set, is the status the replay must come to (MatchAuto, MatchPending or MatchNone);
	// used by the hand-made cases to pin down what they are about.
	Expect string `json:"expect,omitempty"`
}

// CorpusLabel says which candidate is right.
type CorpusLabel struct {
	// Status is MatchConfirmed (ExternalID is right: chosen or confirmed by a person, or pinned by an
	// ID), MatchRejected (none of the candidates is right) or MatchAuto (the matcher applied
	// ExternalID, nobody checked: not used for the metrics).
	Status     string `json:"status"`
	ExternalID string `json:"external_id,omitempty"`
}

// maxCorpusCases bounds one export.
const maxCorpusCases = 10000

// ExportCorpus returns the decided matches (confirmed, rejected and automatic ones) that still have
// their candidates, or that were confirmed. limit <= 0 means the maximum. The queries are built from
// the library as it is now.
func (s *Service) ExportCorpus(ctx context.Context, limit int) (*Corpus, error) {
	if limit <= 0 || limit > maxCorpusCases {
		limit = maxCorpusCases
	}
	type row struct {
		typ      TargetType
		id       int64
		provider string
		ext      string
		status   string
		cands    string
	}
	rows, err := s.DB.QueryContext(ctx, `
		SELECT target_type, target_id, provider, external_id, status, candidates FROM metadata_matches
		WHERE status IN ('auto', 'confirmed', 'rejected') AND (candidates IS NOT NULL OR status = 'confirmed')
		ORDER BY updated_at DESC, target_type, target_id, provider LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	var list []row
	for rows.Next() {
		var r row
		var ext, cands sql.NullString
		if err := rows.Scan(&r.typ, &r.id, &r.provider, &ext, &r.status, &cands); err != nil {
			rows.Close()
			return nil, err
		}
		r.ext, r.cands = ext.String, cands.String
		list = append(list, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	out := &Corpus{Version: CorpusVersion, Cases: []CorpusCase{}}
	for _, r := range list {
		info, err := loadInfo(ctx, s.DB, Target{Type: r.typ, ID: r.id})
		if errors.Is(err, ErrTargetGone) {
			continue
		}
		if err != nil {
			return nil, err
		}
		c := CorpusCase{
			Name: fmt.Sprintf("%s-%d-%s", r.typ, r.id, r.provider), Target: r.typ, Provider: r.provider,
			Query: info.Query, Candidates: []Candidate{}, Label: CorpusLabel{Status: r.status, ExternalID: r.ext},
		}
		if r.cands != "" && json.Unmarshal([]byte(r.cands), &c.Candidates) != nil {
			c.Candidates = []Candidate{}
		}
		for i := range c.Candidates {
			c.Candidates[i].Provider = r.provider
		}
		out.Cases = append(out.Cases, c)
	}
	return out, nil
}

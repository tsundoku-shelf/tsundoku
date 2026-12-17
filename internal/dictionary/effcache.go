package dictionary

import (
	"context"
	"database/sql"
	"sync"
)

// maxConcurrentHints bounds the hint computations running at once on a Store: each issues thousands of
// small queries, and the lookups of the reader must still get a connection of the pool quickly.
const maxConcurrentHints = 2

// maxEffCache is the size at which the cache of effective difficulties is cleared.
const maxEffCache = 200_000

// acquireHints waits for a free hint computation slot or for ctx.
func (s *Store) acquireHints(ctx context.Context) error {
	select {
	case s.hintSem <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Store) releaseHints() { <-s.hintSem }

type familyKey struct {
	word  string
	depth int
}

// effCache holds results that never change while the (read-only) Store is open.
type effCache struct {
	mu     sync.Mutex
	easy   map[string]float64
	family map[familyKey]float64
}

func (c *effCache) getEasy(w string) (float64, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	z, ok := c.easy[w]
	return z, ok
}

func (c *effCache) putEasy(w string, z float64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.easy == nil || len(c.easy) >= maxEffCache {
		c.easy = map[string]float64{}
	}
	c.easy[w] = z
}

func (c *effCache) getFamily(k familyKey) (float64, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	z, ok := c.family[k]
	return z, ok
}

func (c *effCache) putFamily(k familyKey, z float64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.family == nil || len(c.family) >= maxEffCache {
		c.family = map[familyKey]float64{}
	}
	c.family[k] = z
}

// effStmts are the prepared single-word queries of the effective difficulty. A statement is nil if its
// table does not exist (dictionaries installed before it existed); the lookup then finds nothing.
type effStmts struct {
	freq, forms, parts, senses *sql.Stmt
	cache                      effCache
}

func (s *Store) prepareEffective() {
	has := func(table string) bool {
		var one int
		return s.db.QueryRow(`SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = ?`, table).Scan(&one) == nil
	}
	prep := func(table, q string) *sql.Stmt {
		if !has(table) {
			return nil
		}
		st, err := s.db.Prepare(q)
		if err != nil {
			return nil
		}
		return st
	}
	s.eff.freq = prep("freq", `SELECT zipf FROM freq WHERE word_norm = ?`)
	s.eff.forms = prep("forms", `SELECT form_norm FROM forms WHERE lemma_norm = ? LIMIT 40`)
	s.eff.senses = prep("entries", `SELECT senses_json FROM entries WHERE word_norm = ?`)
	if s.hasParts {
		s.eff.parts = prep("parts", `SELECT grp, part_norm, kind FROM parts WHERE word_norm = ? ORDER BY grp LIMIT 24`)
	}
}

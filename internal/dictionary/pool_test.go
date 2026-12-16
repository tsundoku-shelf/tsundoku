package dictionary

import (
	"context"
	"sync"
	"testing"
	"time"
)

// TestNoPoolDeadlockUnderConcurrentHints guards against holding a connection (open rows) while asking
// the pool for another one: with more concurrent requests than connections that deadlocks for good.
func TestNoPoolDeadlockUnderConcurrentHints(t *testing.T) {
	s := formationStore(t, "de", map[string]float64{})
	var lemma string
	if err := s.db.QueryRow(`SELECT lemma_norm FROM forms GROUP BY lemma_norm ORDER BY COUNT(*) DESC LIMIT 1`).Scan(&lemma); err != nil {
		t.Fatal(err)
	}
	var words []string
	rows, err := s.db.Query(`SELECT word_norm FROM entries LIMIT 60`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var w string
		if err := rows.Scan(&w); err != nil {
			t.Fatal(err)
		}
		words = append(words, w)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	sentences := [][]string{words, {lemma}}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			for j := 0; j < 5 && ctx.Err() == nil; j++ {
				s.familyZipf(ctx, lemma, 0)
				if _, err := s.HintsInContext(ctx, sentences, 5); err != nil && ctx.Err() == nil {
					t.Error(err)
					return
				}
				if _, err := s.Hints(ctx, words, 5); err != nil && ctx.Err() == nil {
					t.Error(err)
					return
				}
			}
		}()
	}
	close(start)
	wg.Wait()
	if ctx.Err() != nil {
		t.Fatal("deadlocked: connection pool exhausted by concurrent lookups")
	}
}

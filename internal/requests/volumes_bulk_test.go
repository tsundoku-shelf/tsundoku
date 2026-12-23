package requests

import (
	"errors"
	"reflect"
	"testing"
)

func TestSeriesVolumesBulkEqualsSingle(t *testing.T) {
	s := newFixture(t, false).store
	ctx := t.Context()
	for _, q := range []string{
		`INSERT INTO users (id, username, password_hash, role) VALUES (90, 'bulk', 'x', 'reader')`,
		`INSERT INTO libraries (id, name, root_path, kind) VALUES (90, 'Bulk', '/bulk', 'manga')`,
		`INSERT INTO series (id, library_id, title, total_volumes, volumes_checked_at, status, marked_complete) VALUES
			(901, 90, 'known', 6, datetime('now'), 'ended', 0), (902, 90, 'lookups', 3, NULL, NULL, 0), (903, 90, 'manual', NULL, NULL, NULL, 0),
			(904, 90, 'requests', 4, NULL, NULL, 0), (905, 90, 'complete', 2, NULL, NULL, 1), (906, 90, 'none', NULL, NULL, NULL, 0)`,
		`INSERT INTO books (id, library_id, series_id, path, format, title, number, size_bytes) VALUES
			(901, 90, 901, '/bulk/1', 'cbz', 'a', 2, 1), (902, 90, 901, '/bulk/2', 'cbz', 'b', 1, 1), (903, 90, 901, '/bulk/3', 'cbz', 'c', 2, 1),
			(904, 90, 904, '/bulk/4', 'cbz', 'd', 1, 1)`,
		`INSERT INTO series_known_volumes (series_id, number, release_date, provider, title, author) VALUES
			(901, 7, '2999-01-01', 'p', 'Seven', 'A'), (901, 3, '', 'p', 'Three', ''), (902, 1, '', 'p', 'One', 'A'), (903, 2, '2001', 'p', 'Two', 'B'), (903, 1, '', 'p', '', '')`,
		`INSERT INTO series_volume_lookups (series_id, number, title, release_date, provider, author) VALUES
			(902, 1, '', '2002', 'l', ''), (902, 2, 'Zwei', '2003', 'l', 'C'), (902, 9, 'Neun', '2003', 'l', ''), (902, 3, 'ignored', '', '', '')`,
		`INSERT INTO series_manual_volumes (series_id, number, title, author, release_date, hidden, added) VALUES
			(903, 2, '', '', '', 1, 0), (903, 1, 'Eins', 'D', '1999', 0, 0), (903, 5, 'Fuenf', '', '', 0, 1)`,
		`INSERT INTO requests (user_id, media_type, title, volume, series_id, status) VALUES
			(90, 'manga', 'x', 2, 904, 'pending'), (90, 'manga', 'x', 3, 904, 'approved'), (90, 'manga', 'x', 4, 904, 'cancelled'), (90, 'manga', 'x', NULL, 904, 'pending')`,
	} {
		if _, err := s.DB.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	ids := []int64{901, 902, 903, 904, 905, 906, 999}
	bulk, err := s.SeriesVolumesBulk(ctx, ids)
	if err != nil || len(bulk) != 6 {
		t.Fatalf("bulk: %d %v", len(bulk), err)
	}
	for _, id := range ids[:6] {
		one, err := s.SeriesVolumes(ctx, id)
		if err != nil || !reflect.DeepEqual(one, bulk[id]) {
			t.Errorf("series %d: %+v != %+v (%v)", id, one, bulk[id], err)
		}
	}
	if v := bulk[901]; !reflect.DeepEqual(v.Owned, []float64{1, 2}) || !v.Info.Finished || v.Info.Titles[3] != "Three" {
		t.Errorf("known: %+v", v)
	}
	if v := bulk[902]; v.Info.Titles[2] != "Zwei" || v.Info.Titles[1] != "" || v.Info.Sources[1] != "l" || len(v.Info.Known) != 2 {
		t.Errorf("lookups: %+v", v.Info)
	}
	if v := bulk[903]; !v.Info.Hidden[2] || !v.Info.Added[5] || v.Info.Titles[1] != "Eins" || len(v.Info.Known) != 2 {
		t.Errorf("manual: %+v", v.Info)
	}
	if v := bulk[904]; len(v.Requested) != 2 || *v.Requested[0].Volume != 3 {
		t.Errorf("requests: %+v", v.Requested)
	}
	if !bulk[905].MarkedComplete || bulk[906].Info.HasInfo() {
		t.Error("complete or no info")
	}
	if _, err := s.SeriesVolumes(ctx, 999); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown: %v", err)
	}
	if _, err := s.ProviderVolumes(ctx, 999); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown provider volumes: %v", err)
	}
	many := make([]int64, 40000, 40001)
	for i := range many {
		many[i] = int64(100000 + i)
	}
	if m, err := s.SeriesVolumesBulk(ctx, append(many, 901)); err != nil || len(m) != 1 {
		t.Fatalf("many: %d %v", len(m), err)
	}
}

package db

// NextBookID and NextSeriesID are SQL expressions for an explicit id above every id ever used in the
// table (see migrations/0038_id_high_water.sql). Use them as the id value of INSERT INTO books / series,
// so a deleted row's id is never handed out again.
const (
	NextBookID   = `(SELECT MAX(x) + 1 FROM (SELECT COALESCE(MAX(id), 0) AS x FROM books UNION ALL SELECT last_id FROM id_high_water WHERE tbl = 'books'))`
	NextSeriesID = `(SELECT MAX(x) + 1 FROM (SELECT COALESCE(MAX(id), 0) AS x FROM series UNION ALL SELECT last_id FROM id_high_water WHERE tbl = 'series'))`
)

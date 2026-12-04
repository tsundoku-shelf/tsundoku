-- Instance-wide metadata options (not per provider): key and value as text. Known keys:
-- prefer_plot_summaries ('true' / 'false', default true). See docs/metadata.md.
CREATE TABLE metadata_settings (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);

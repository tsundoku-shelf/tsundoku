-- A whole book read aloud ahead of time (package narration): one audio file per book, made sentence by
-- sentence. AUTOINCREMENT, because the file is named after the id and an id must never be used again.
CREATE TABLE narrations (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    book_id     INTEGER NOT NULL UNIQUE REFERENCES books(id) ON DELETE CASCADE,
    status      TEXT NOT NULL CHECK (status IN ('queued', 'running', 'stopped', 'done', 'failed')),
    error       TEXT NOT NULL DEFAULT '',   -- '', disk, service, voice, failed
    queued      INTEGER NOT NULL,           -- order of the queue
    voice       TEXT NOT NULL,
    voice_name  TEXT NOT NULL,
    engine      TEXT NOT NULL,
    model       TEXT NOT NULL,
    langs       TEXT NOT NULL,              -- primary languages, separated by spaces
    -- Counters, so that asking for the progress does not count the sentences.
    total       INTEGER NOT NULL DEFAULT 0, -- sentences
    done        INTEGER NOT NULL DEFAULT 0, -- finished and skipped sentences
    total_chars INTEGER NOT NULL DEFAULT 0, -- characters, without the skipped ones
    done_chars  INTEGER NOT NULL DEFAULT 0,
    bytes       INTEGER NOT NULL DEFAULT 0, -- end of the last recorded sentence in the file
    revision    INTEGER NOT NULL DEFAULT 1,
    updated_at  TEXT NOT NULL DEFAULT (datetime('now'))
);

CREATE TABLE narration_sentences (
    narration_id INTEGER NOT NULL REFERENCES narrations(id) ON DELETE CASCADE,
    pos          INTEGER NOT NULL,
    key          TEXT NOT NULL,
    lang         TEXT NOT NULL,             -- language the voice service is asked for
    voice        TEXT NOT NULL,
    text         TEXT NOT NULL,             -- emptied once finished or skipped: no copy of the book stays
    chars        INTEGER NOT NULL,
    audio_offset INTEGER NOT NULL DEFAULT 0,
    audio_length INTEGER NOT NULL DEFAULT 0,
    state        TEXT NOT NULL DEFAULT 'pending' CHECK (state IN ('pending', 'done', 'skipped')),
    PRIMARY KEY (narration_id, pos)
) WITHOUT ROWID;
CREATE UNIQUE INDEX idx_narration_sentences_key ON narration_sentences(narration_id, key);
CREATE INDEX idx_narration_sentences_pending ON narration_sentences(narration_id, pos) WHERE state = 'pending';

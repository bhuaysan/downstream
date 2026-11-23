-- 0001_init: the M2 schema. Times are RFC 3339 strings in UTC; booleans are
-- 0/1 integers. Every table that belongs to a job cascades on job delete.

CREATE TABLE servers (
    id             TEXT PRIMARY KEY,
    name           TEXT    NOT NULL,
    host           TEXT    NOT NULL,
    port           INTEGER NOT NULL,
    tls            INTEGER NOT NULL DEFAULT 1,
    username       TEXT    NOT NULL DEFAULT '',
    password       TEXT    NOT NULL DEFAULT '',
    connections    INTEGER NOT NULL,
    priority       INTEGER NOT NULL DEFAULT 0,
    enabled        INTEGER NOT NULL DEFAULT 1,
    status         TEXT    NOT NULL DEFAULT 'untested',
    last_tested_at TEXT
);

-- The repository arrives with M4. The URL is stored without the API key.
CREATE TABLE indexers (
    id             TEXT PRIMARY KEY,
    name           TEXT    NOT NULL,
    url            TEXT    NOT NULL,
    api_key        TEXT    NOT NULL DEFAULT '',
    enabled        INTEGER NOT NULL DEFAULT 1,
    status         TEXT    NOT NULL DEFAULT 'untested',
    last_search_at TEXT
);

CREATE TABLE categories (
    id                 TEXT PRIMARY KEY,
    name               TEXT    NOT NULL UNIQUE,
    folder             TEXT    NOT NULL DEFAULT '',
    indexer_categories TEXT    NOT NULL DEFAULT '[]', -- JSON array of Newznab ids
    post_process       INTEGER NOT NULL DEFAULT 1,
    is_default         INTEGER NOT NULL DEFAULT 0
);

INSERT INTO categories (id, name, folder, is_default) VALUES ('default', 'Default', '', 1);

-- Key/value settings; value is JSON.
CREATE TABLE settings (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);

CREATE TABLE jobs (
    id               TEXT PRIMARY KEY,
    name             TEXT    NOT NULL,
    dir              TEXT    NOT NULL,          -- job directory name under the incomplete path
    category_id      TEXT    NOT NULL REFERENCES categories (id),
    state            TEXT    NOT NULL,
    position         INTEGER,                   -- 0 = next; NULL once the job left the queue
    source           TEXT    NOT NULL,
    nzb              BLOB,                      -- gzip-compressed NZB; NULL once finished
    password         TEXT    NOT NULL DEFAULT '',
    size_bytes       INTEGER NOT NULL DEFAULT 0,
    done_bytes       INTEGER NOT NULL DEFAULT 0,
    missing_articles INTEGER NOT NULL DEFAULT 0,
    total_articles   INTEGER NOT NULL DEFAULT 0,
    added_at         TEXT    NOT NULL,
    started_at       TEXT,
    finished_at      TEXT,
    failure_reason   TEXT    NOT NULL DEFAULT '',
    failure_output   TEXT    NOT NULL DEFAULT '',
    output_path      TEXT    NOT NULL DEFAULT ''
);

CREATE UNIQUE INDEX jobs_position ON jobs (position) WHERE position IS NOT NULL;

CREATE TABLE job_files (
    id               INTEGER PRIMARY KEY,
    job_id           TEXT    NOT NULL REFERENCES jobs (id) ON DELETE CASCADE,
    idx              INTEGER NOT NULL,          -- position in the parsed NZB
    name             TEXT    NOT NULL,
    kind             TEXT    NOT NULL,          -- nzb.Kind.String()
    segment_count    INTEGER NOT NULL,
    size_bytes       INTEGER NOT NULL,          -- sum of NZB segment bytes (encoded)
    file_size        INTEGER,                   -- =ybegin size; NULL until the first part
    held_back        INTEGER NOT NULL DEFAULT 0,
    complete         INTEGER NOT NULL DEFAULT 0,
    damaged_segments INTEGER NOT NULL DEFAULT 0,
    UNIQUE (job_id, idx)
);

-- One bit per segment index (position in nzb.File.Segments), LSB first.
CREATE TABLE segments_done (
    file_id INTEGER PRIMARY KEY REFERENCES job_files (id) ON DELETE CASCADE,
    done    BLOB NOT NULL,
    missing BLOB NOT NULL
);

CREATE TABLE job_servers (
    job_id    TEXT    NOT NULL REFERENCES jobs (id) ON DELETE CASCADE,
    server_id TEXT    NOT NULL,                 -- no FK: usage outlives a deleted server
    articles  INTEGER NOT NULL DEFAULT 0,
    bytes     INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (job_id, server_id)
);

CREATE TABLE job_stages (
    job_id     TEXT    NOT NULL REFERENCES jobs (id) ON DELETE CASCADE,
    stage      TEXT    NOT NULL,
    started_at TEXT    NOT NULL,
    duration   REAL,                            -- seconds; NULL while running
    PRIMARY KEY (job_id, started_at, stage)
);

CREATE TABLE history (
    job_id         TEXT PRIMARY KEY REFERENCES jobs (id) ON DELETE CASCADE,
    name           TEXT    NOT NULL,
    category       TEXT    NOT NULL,
    status         TEXT    NOT NULL,            -- completed | failed
    size_bytes     INTEGER NOT NULL,
    finished_at    TEXT    NOT NULL,
    duration       REAL    NOT NULL,
    output_path    TEXT    NOT NULL DEFAULT '',
    failure_reason TEXT    NOT NULL DEFAULT '',
    failed_stage   TEXT    NOT NULL DEFAULT ''
);

CREATE INDEX history_finished_at ON history (finished_at DESC);

CREATE TABLE job_log (
    id      INTEGER PRIMARY KEY,
    job_id  TEXT NOT NULL REFERENCES jobs (id) ON DELETE CASCADE,
    at      TEXT NOT NULL,
    stage   TEXT NOT NULL,
    level   TEXT NOT NULL,                      -- info | warn | error
    message TEXT NOT NULL
);

CREATE INDEX job_log_job ON job_log (job_id, id);

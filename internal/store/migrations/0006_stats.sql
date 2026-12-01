-- 0006_stats: M13 statistics (docs/api.md "Statistics").
--
-- Statistics are durable: deleting history entries, jobs, servers or
-- indexers does not shrink them. None of the tables below has a foreign
-- key; rows are kept by id or name until ResetStats clears them.
--
-- day columns are the local calendar day (YYYY-MM-DD) in the daemon's time
-- zone. Go writes them as t.In(time.Local).Format("2006-01-02");
-- the backfill uses date(finished_at, 'localtime'), which modernc's SQLite
-- computes from the same TZ (checked across DST and fractional seconds).

-- The indexer a search grab came from, by name; '' for uploads, URLs,
-- the watch folder and jobs added before 0006.
ALTER TABLE jobs ADD COLUMN indexer TEXT NOT NULL DEFAULT '';

-- One row per finished job, written in the same transaction as its
-- history row (FinishJobWithDamage). A retried job keeps one row: its
-- next finish replaces it with the final outcome. Byte and time columns
-- cover every run of the job (job_servers and job_stages accumulate over
-- retries). A stage column is NULL when the job never ran that stage.
CREATE TABLE job_stats (
    job_id           TEXT    PRIMARY KEY,
    finished_at      TEXT    NOT NULL,         -- RFC 3339 UTC, as history
    day              TEXT    NOT NULL,         -- local YYYY-MM-DD of finished_at
    status           TEXT    NOT NULL,         -- completed | failed
    category         TEXT    NOT NULL,         -- category name at finish
    source           TEXT    NOT NULL,         -- search | upload | url | watch
    indexer          TEXT    NOT NULL DEFAULT '',
    size_bytes       INTEGER NOT NULL DEFAULT 0,
    downloaded_bytes INTEGER NOT NULL DEFAULT 0, -- article bytes, sum of job_servers
    missing_articles INTEGER NOT NULL DEFAULT 0,
    total_articles   INTEGER NOT NULL DEFAULT 0,
    download_secs    REAL,                     -- NULL: the stage did not run
    verify_secs      REAL,
    repair_secs      REAL,
    extract_secs     REAL,
    failed_stage     TEXT    NOT NULL DEFAULT ''
);

CREATE INDEX job_stats_day ON job_stats (day);

-- Backfill from the history that exists. A stage row without a duration
-- is the last stage before the finish (or the terminal row, which the
-- stage filter leaves out); it counts up to the job's finished_at. SUM
-- over no rows is NULL, so a stage that never ran stays NULL.
INSERT INTO job_stats (job_id, finished_at, day, status, category, source, indexer,
    size_bytes, downloaded_bytes, missing_articles, total_articles,
    download_secs, verify_secs, repair_secs, extract_secs, failed_stage)
SELECT h.job_id, h.finished_at, date(h.finished_at, 'localtime'), h.status, h.category,
    j.source, j.indexer, h.size_bytes,
    COALESCE((SELECT SUM(bytes) FROM job_servers WHERE job_id = h.job_id), 0),
    j.missing_articles, j.total_articles,
    (SELECT SUM(COALESCE(st.duration,
                (julianday(h.finished_at) - julianday(st.started_at)) * 86400.0))
     FROM job_stages st WHERE st.job_id = h.job_id AND st.stage = 'downloading'),
    (SELECT SUM(COALESCE(st.duration,
                (julianday(h.finished_at) - julianday(st.started_at)) * 86400.0))
     FROM job_stages st WHERE st.job_id = h.job_id AND st.stage = 'verifying'),
    (SELECT SUM(COALESCE(st.duration,
                (julianday(h.finished_at) - julianday(st.started_at)) * 86400.0))
     FROM job_stages st WHERE st.job_id = h.job_id AND st.stage = 'repairing'),
    (SELECT SUM(COALESCE(st.duration,
                (julianday(h.finished_at) - julianday(st.started_at)) * 86400.0))
     FROM job_stages st WHERE st.job_id = h.job_id AND st.stage = 'extracting'),
    h.failed_stage
FROM history h JOIN jobs j ON j.id = h.job_id;

-- server_usage is rebuilt without ON DELETE CASCADE, so a deleted server
-- keeps its days. server_name is a snapshot of the name for statistics
-- (SaveProgress refreshes it on every booking); missing counts the
-- articles this server did not have (430) that day. The table has no
-- foreign key any more and nothing references it, so the rebuild works
-- with foreign_keys=ON inside the migration transaction (the pragma
-- cannot change inside a transaction anyway).
CREATE TABLE server_usage_new (
    server_id   TEXT    NOT NULL,
    server_name TEXT    NOT NULL DEFAULT '',
    day         TEXT    NOT NULL,
    articles    INTEGER NOT NULL DEFAULT 0,
    bytes       INTEGER NOT NULL DEFAULT 0,
    missing     INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (server_id, day)
);

INSERT INTO server_usage_new (server_id, server_name, day, articles, bytes)
SELECT u.server_id, COALESCE(s.name, ''), u.day, u.articles, u.bytes
FROM server_usage u LEFT JOIN servers s ON s.id = u.server_id;

DROP TABLE server_usage;
ALTER TABLE server_usage_new RENAME TO server_usage;

-- Searches, failed searches, the summed latency and grabs per indexer name
-- and local day. Keyed by name, so a deleted indexer keeps its rows.
CREATE TABLE indexer_usage (
    indexer_name   TEXT    NOT NULL,
    day            TEXT    NOT NULL,
    searches       INTEGER NOT NULL DEFAULT 0,
    errors         INTEGER NOT NULL DEFAULT 0,
    latency_ms_sum INTEGER NOT NULL DEFAULT 0,
    grabs          INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (indexer_name, day)
);

-- 0002_search: M4 indexers and search (docs/search.md, "Store").

-- Cached t=caps answer as JSON (indexer.Caps), NULL until first fetched.
ALTER TABLE indexers ADD COLUMN caps TEXT;
ALTER TABLE indexers ADD COLUMN caps_fetched_at TEXT;

-- The last searches, newest first; the repository keeps at most 10.
CREATE TABLE search_history (
    query TEXT PRIMARY KEY,
    at    TEXT NOT NULL
);

CREATE INDEX search_history_at ON search_history (at DESC);

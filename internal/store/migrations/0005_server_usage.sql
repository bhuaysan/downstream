-- 0005_server_usage: M12 block accounts (docs/block-accounts.md).

-- The size of a prepaid block in bytes (0 = no block) and how much of it
-- is used. SaveProgress adds the received article bytes to
-- quota_used_bytes while quota_bytes > 0; the owner corrects it in the UI.
ALTER TABLE servers ADD COLUMN quota_bytes INTEGER NOT NULL DEFAULT 0;
ALTER TABLE servers ADD COLUMN quota_used_bytes INTEGER NOT NULL DEFAULT 0;

-- Article bytes and articles received per server and local day
-- (YYYY-MM-DD in the daemon's TZ). Written by SaveProgress in the same
-- transaction as the resume checkpoint. Unlike job_servers it outlives
-- jobs and history, and goes with its server.
CREATE TABLE server_usage (
    server_id TEXT    NOT NULL REFERENCES servers (id) ON DELETE CASCADE,
    day       TEXT    NOT NULL,
    articles  INTEGER NOT NULL DEFAULT 0,
    bytes     INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (server_id, day)
);

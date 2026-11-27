-- 0003_sabnzbd: M7 SABnzbd API (docs/specs/sabnzbd.md).

-- When a delete through the SABnzbd API archived the entry; NULL while the
-- SABnzbd history still lists it. Downstream's own history ignores it.
ALTER TABLE history ADD COLUMN archived_at TEXT;

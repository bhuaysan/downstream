-- 0004_pause_reason: M10 the engine pause reason survives a restart.

-- Why the engine paused the job on its own (files changed on disk, job
-- folder removed), as a plain sentence for the UI; '' for a job the engine
-- did not pause. Only meaningful while state = 'paused'.
ALTER TABLE jobs ADD COLUMN pause_reason TEXT NOT NULL DEFAULT '';

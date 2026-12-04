-- A fork is a session that inherits the history of another session, its source, up to
-- a fixed event sequence, its cutoff. The history stays in the source. A fork is a
-- top-level session, so the fork link is separate from parent_id. Existing sessions are
-- not forks.
ALTER TABLE sessions ADD COLUMN fork_source TEXT REFERENCES sessions(id);
ALTER TABLE sessions ADD COLUMN fork_cutoff INTEGER NOT NULL DEFAULT 0;

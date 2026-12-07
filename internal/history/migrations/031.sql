-- The recency of a run is the time and the sequence of its latest recency event: its
-- start, or an input that is not quiet. The session list orders by recency, so output
-- and run status changes do not move a session. recency_seq 0 means that the recency is
-- not known yet.
ALTER TABLE runs ADD COLUMN recency TEXT NOT NULL DEFAULT '';
ALTER TABLE runs ADD COLUMN recency_seq INTEGER NOT NULL DEFAULT 0;
-- All events of a run without blocks are rows. The server reads the blocks of the other
-- runs after the start.
UPDATE runs SET (recency, recency_seq) = (
    SELECT created, seq FROM events WHERE run_id=runs.id AND session_id=runs.session_id
        AND (kind='start' OR (kind='input' AND quiet=0)) ORDER BY seq DESC LIMIT 1)
    WHERE NOT EXISTS (SELECT 1 FROM terminal_blocks WHERE run_id=runs.id)
        AND EXISTS (SELECT 1 FROM events WHERE run_id=runs.id AND session_id=runs.session_id
            AND (kind='start' OR (kind='input' AND quiet=0)));

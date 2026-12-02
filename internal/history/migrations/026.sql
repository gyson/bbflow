-- A compacted terminal keeps its recording events in a few compressed blocks in place of
-- one row for each event. A block holds the events of one run in sequence order. The
-- upgrade adds no blocks: the server compacts each ended terminal after its start.
-- first_seq and last_seq are the first and the last event of the block. Other events of
-- the run can stay rows between them. events counts the events of the block, and bytes
-- counts their data bytes before compression. meta and data are compressed: meta has the
-- sequence, kind, time, quiet flag, and data length of each event, and data has their
-- data bytes.
CREATE TABLE terminal_blocks (
    run_id TEXT NOT NULL REFERENCES runs(id), first_seq INTEGER NOT NULL,
    last_seq INTEGER NOT NULL, events INTEGER NOT NULL, bytes INTEGER NOT NULL,
    meta BLOB NOT NULL, data BLOB NOT NULL,
    UNIQUE (run_id, first_seq)
);

-- blocks is the format of the compacted recording of a run, or 0 for a run that the
-- server did not compact yet: a live terminal, or an ended terminal that waits.
ALTER TABLE runs ADD COLUMN blocks INTEGER NOT NULL DEFAULT 0;

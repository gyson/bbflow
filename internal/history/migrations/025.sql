-- The row log holds the text rows that left the screen of each terminal. It is derived
-- from the output events, and the server can build it again from them. The upgrade
-- adds no rows: the server fills the log of each earlier terminal after its start.
-- row counts the rows of one run and never repeats. seq is the output event that moved
-- the row out of the screen. wrapped is 1 when the row continues the row before it.
CREATE TABLE terminal_rows (
    run_id TEXT NOT NULL REFERENCES runs(id), row INTEGER NOT NULL,
    wrapped INTEGER NOT NULL DEFAULT 0 CHECK(wrapped IN (0,1)),
    text TEXT NOT NULL, seq INTEGER NOT NULL,
    PRIMARY KEY (run_id, row)
) WITHOUT ROWID;

-- row_log is the format of the complete row log of a run, or 0 for a run without one: a
-- live terminal, or an earlier terminal that the server did not replay yet.
ALTER TABLE runs ADD COLUMN row_log INTEGER NOT NULL DEFAULT 0;

-- Search history read the output index. It reads the row log now, and no other read
-- uses the index.
DROP INDEX events_output_run;

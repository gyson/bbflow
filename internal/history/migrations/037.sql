-- A saved plugin manifest can have apiVersion 2: `terminal`, `chat`, and `title` with
-- the bindings of each mode, the startup steps of a terminal, the environment variables
-- of a mode, and the protocol of a chat. A chat turn runs without a PTY, and its run
-- records stdin, stdout, and stderr events. A bbflow that supports only format 36
-- cannot read that manifest or these events, so the new format makes it reject the
-- database. The upgrade changes no data. bbflow reads a saved manifest of apiVersion 1,
-- and it writes apiVersion 2 at the next save of the settings.
SELECT 1;

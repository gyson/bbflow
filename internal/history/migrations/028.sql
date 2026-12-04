-- A tool has no Code Mode value, and a draft has none. bbflow no longer adds the Code
-- Mode variable to the command of Claude Code. The user can set that variable in the
-- shell or in the settings of Claude Code.
-- Each tool gets the choice of what a session start does with the first message of the
-- message editor. A built-in tool passes the message in its startup command. A custom
-- tool has no known prompt argument, so its message stays in the message editor.
-- The upgrade keeps the order of the tools, the settings revision, and the preparation
-- revisions.
UPDATE settings SET data = json_set(data, '$.tools', json((
  SELECT json_group_array(json(tool)) FROM (
    SELECT json_set(json_remove(value, '$.codeMode'), '$.firstMessage',
      CASE WHEN json_extract(value, '$.type') IN ('codex', 'claude', 'agy') THEN 'argument' ELSE 'manual' END) AS tool
    FROM json_each(data, '$.tools') ORDER BY key)))) WHERE id=1;

UPDATE preparations SET data = json_remove(data, '$.codeMode');

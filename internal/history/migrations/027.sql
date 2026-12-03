-- Migration 17 kept the earlier name of a saved tool that became a built-in tool.
-- Remove the built-in Code Puppy tool, reset a Code Puppy title tool to none, and
-- rename each remaining built-in tool to the standard name of its agent type.
-- If a custom tool uses that name, add the suffix " (built-in)".
-- If that name is also taken, keep an existing free random suffix or pick the first
-- free numbered suffix " (built-in 2)", " (built-in 3)", and so on.
-- If the removed built-in Code Puppy tool was the default tool, select Shell when it is
-- on, or else the first remaining tool that is on, or turn Shell on when none is on.
-- The upgrade keeps tool IDs, commands, options, order, and the settings revision.
WITH RECURSIVE presets(type, name) AS (
  SELECT 'codex', 'Codex'
  UNION ALL SELECT 'claude', 'Claude Code'
  UNION ALL SELECT 'agy', 'Antigravity'
), tools AS (
  SELECT t.key AS position, t.value AS value,
    coalesce(json_extract(t.value, '$.id'), '') AS id,
    coalesce(json_extract(t.value, '$.builtin'), 0) AS builtin,
    coalesce(json_extract(t.value, '$.type'), '') AS type,
    coalesce(json_extract(t.value, '$.name'), '') AS name,
    coalesce(json_extract(t.value, '$.enabled'), 0) AS enabled
  FROM json_each((SELECT data FROM settings WHERE id=1), '$.tools') AS t
), removed AS (
  SELECT id FROM tools WHERE builtin AND type = 'code-puppy'
), kept AS (
  SELECT * FROM tools WHERE NOT (builtin AND type = 'code-puppy')
), custom AS (
  SELECT name FROM kept WHERE NOT builtin
), seq(n) AS (
  SELECT 2
  UNION ALL
  SELECT n + 1 FROM seq WHERE n < (SELECT count(*) + 2 FROM custom)
), next_tools AS (
  SELECT coalesce(json_group_array(json(tool)), '[]') AS arr FROM (
    SELECT CASE WHEN t.builtin AND p.name IS NOT NULL
      THEN json_set(t.value, '$.name', CASE
        WHEN NOT EXISTS (SELECT 1 FROM custom WHERE custom.name = p.name) THEN p.name
        WHEN NOT EXISTS (SELECT 1 FROM custom WHERE custom.name = p.name || ' (built-in)') THEN p.name || ' (built-in)'
        WHEN t.name GLOB p.name || ' (built-in [0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f])'
          AND NOT EXISTS (SELECT 1 FROM custom WHERE custom.name = t.name) THEN t.name
        ELSE (
          SELECT p.name || ' (built-in ' || seq.n || ')'
          FROM seq
          WHERE NOT EXISTS (SELECT 1 FROM custom WHERE custom.name = p.name || ' (built-in ' || seq.n || ')')
          ORDER BY seq.n LIMIT 1
        ) END)
      ELSE t.value END AS tool
    FROM kept AS t LEFT JOIN presets AS p ON p.type = t.type
    ORDER BY t.position)
), fallback AS (
  SELECT coalesce((SELECT id FROM kept WHERE enabled ORDER BY position LIMIT 1), '') AS id
)
UPDATE settings SET data = json_set(data,
  '$.tools', json((SELECT arr FROM next_tools)),
  '$.defaultTool', CASE
    WHEN json_extract(data, '$.defaultTool') IN (SELECT id FROM removed) THEN
      CASE WHEN NOT coalesce(json_extract(data, '$.shellOff'), 0) THEN '' ELSE (SELECT id FROM fallback) END
    ELSE json_extract(data, '$.defaultTool') END,
  '$.shellOff', CASE
    WHEN json_extract(data, '$.defaultTool') IN (SELECT id FROM removed)
      AND coalesce(json_extract(data, '$.shellOff'), 0)
      AND (SELECT id FROM fallback) = '' THEN json('false')
    ELSE CASE WHEN coalesce(json_extract(data, '$.shellOff'), 0) THEN json('true') ELSE json('false') END END,
  '$.titleTool', CASE WHEN json_extract(data, '$.titleTool') = 'code-puppy' THEN 'none' ELSE json_extract(data, '$.titleTool') END,
  '$.titleModel', CASE WHEN json_extract(data, '$.titleTool') = 'code-puppy' THEN '' ELSE json_extract(data, '$.titleModel') END,
  '$.titleEffort', CASE WHEN json_extract(data, '$.titleTool') = 'code-puppy' THEN '' ELSE json_extract(data, '$.titleEffort') END
) WHERE id=1;

-- Preparations with toolType "code-puppy" become custom preparations. When model and
-- permission options are empty, keep the command unchanged. Otherwise trim only trailing
-- ASCII spaces from the base command before appending the options, matching the previous
-- command builder. The upgrade keeps the preparation revisions.
UPDATE preparations SET data = json_set(data,
  '$.toolType', 'custom',
  '$.command', CASE
    WHEN coalesce(json_extract(data, '$.model'), '') = ''
      AND coalesce(json_extract(data, '$.permission'), '') NOT IN ('yolo', 'confirm')
    THEN coalesce(json_extract(data, '$.command'), '')
    ELSE rtrim(coalesce(json_extract(data, '$.command'), ''), ' ')
      || CASE WHEN coalesce(json_extract(data, '$.model'), '') <> '' THEN ' --model ' || json_extract(data, '$.model') ELSE '' END
      || CASE json_extract(data, '$.permission') WHEN 'yolo' THEN ' --yolo true' WHEN 'confirm' THEN ' --yolo false' ELSE '' END
    END,
  '$.model', '',
  '$.effort', '',
  '$.permission', ''
) WHERE json_extract(data, '$.toolType') = 'code-puppy';

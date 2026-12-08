-- Pi becomes a built-in plugin with sessions, so each instance gets its tool. The tool
-- starts off. An upgraded instance already ran its tool check, so the user turns the tool
-- on in Settings. A new instance runs the tool check at its first start, and the check
-- turns the tool on when it finds pi.
-- The ID of the tool is builtin-pi, or a random ID when a saved tool has that ID. Its name
-- is Pi. When another tool has that name, without regard to case, the name gets the
-- suffix " (built-in)". When that name is taken too, it gets the first free numbered
-- suffix " (built-in 2)", " (built-in 3)", and so on.
-- The tool comes after the last built-in tool, so the built-in tools stay before the
-- external plugin tools, as a save sorts them. The upgrade keeps the other tools, their
-- order, and the settings revision.
WITH RECURSIVE tools AS (
  SELECT t.key AS position, t.value AS value,
    coalesce(json_extract(t.value, '$.id'), '') AS id,
    lower(coalesce(json_extract(t.value, '$.name'), '')) AS name,
    coalesce(json_extract(t.value, '$.origin'), '') AS origin
  FROM json_each((SELECT data FROM settings WHERE id=1), '$.tools') AS t
), seq(n) AS (
  SELECT 2
  UNION ALL
  SELECT n + 1 FROM seq WHERE n < (SELECT count(*) + 2 FROM tools)
), pi(value, position) AS (
  SELECT json_object(
      'id', CASE WHEN EXISTS (SELECT 1 FROM tools WHERE id = 'builtin-pi')
        THEN lower(hex(randomblob(16))) ELSE 'builtin-pi' END,
      'name', CASE
        WHEN NOT EXISTS (SELECT 1 FROM tools WHERE name = 'pi') THEN 'Pi'
        WHEN NOT EXISTS (SELECT 1 FROM tools WHERE name = 'pi (built-in)') THEN 'Pi (built-in)'
        ELSE (
          SELECT 'Pi (built-in ' || seq.n || ')'
          FROM seq
          WHERE NOT EXISTS (SELECT 1 FROM tools WHERE name = 'pi (built-in ' || seq.n || ')')
          ORDER BY seq.n LIMIT 1
        ) END,
      'command', 'pi --tui-mode regular', 'type', 'pi', 'origin', 'builtin',
      'profiles', json('[]'), 'defaultProfile', '', 'enabled', json('false'), 'path', '',
      'firstMessage', 'argument'),
    coalesce((SELECT max(position) FROM tools WHERE origin = 'builtin'), -1) + 0.5
)
UPDATE settings SET data = json_set(data, '$.tools', json((
  SELECT json_group_array(json(value)) FROM (
    SELECT value, position FROM tools
    UNION ALL
    SELECT value, position FROM pi
    ORDER BY position)))) WHERE id=1;

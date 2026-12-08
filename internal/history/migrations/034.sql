-- Custom tools and the custom title tool are removed. The upgrade removes each tool with
-- origin "custom" from the settings. A default tool that was removed becomes Shell. When
-- Shell is off, the first remaining tool that is on becomes the default tool. When no
-- tool is on, Shell turns on and becomes the default tool. A title tool of "custom"
-- becomes "none", and the upgrade removes titleCommand. The upgrade keeps the order of
-- the other tools and the settings revision.
UPDATE settings SET data = json_remove(json_set(data,
  '$.tools', json((
    SELECT json_group_array(json(value)) FROM (
      SELECT value FROM json_each(data, '$.tools')
      WHERE coalesce(json_extract(value, '$.origin'), '') <> 'custom' ORDER BY key))),
  '$.titleTool', CASE WHEN json_extract(data, '$.titleTool') = 'custom' THEN 'none' ELSE json_extract(data, '$.titleTool') END
), '$.titleCommand') WHERE id=1;

UPDATE settings SET data = CASE
  WHEN coalesce(json_extract(data, '$.defaultTool'), '') = '' OR EXISTS (
    SELECT 1 FROM json_each(data, '$.tools') WHERE json_extract(value, '$.id') = json_extract(data, '$.defaultTool'))
  THEN data
  WHEN NOT coalesce(json_extract(data, '$.shellOff'), 0) THEN json_set(data, '$.defaultTool', '')
  WHEN EXISTS (SELECT 1 FROM json_each(data, '$.tools') WHERE json_extract(value, '$.enabled'))
  THEN json_set(data, '$.defaultTool', (
    SELECT json_extract(value, '$.id') FROM json_each(data, '$.tools')
    WHERE json_extract(value, '$.enabled') ORDER BY key LIMIT 1))
  ELSE json_set(data, '$.defaultTool', '', '$.shellOff', json('false'))
END WHERE id=1;

-- A draft with a custom tool becomes a Shell draft. A preparation of a start that began,
-- also of a start that did not complete, keeps its tool, because it is history. The
-- upgrade keeps the preparation revisions.
UPDATE preparations SET data = json_set(data,
  '$.toolId', '', '$.toolName', 'Shell', '$.toolType', '', '$.command', '')
WHERE state = 'draft' AND json_extract(data, '$.toolType') = 'custom';

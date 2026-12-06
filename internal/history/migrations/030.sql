-- Store third-party plugin manifests in settings.plugins, and replace each tool's
-- boolean builtin flag with origin ("builtin", "external", or "custom").
-- Existing built-in tools keep their IDs, names, options, and order.
-- The upgrade keeps the settings revision.
UPDATE settings SET data = json_set(data,
  '$.plugins', json('[]'),
  '$.tools', json((
    SELECT json_group_array(json(tool)) FROM (
      SELECT json_set(json_remove(value, '$.builtin'),
        '$.origin', CASE WHEN coalesce(json_extract(value, '$.builtin'), 0) THEN 'builtin' ELSE 'custom' END) AS tool
      FROM json_each(data, '$.tools') ORDER BY key)))) WHERE id=1;

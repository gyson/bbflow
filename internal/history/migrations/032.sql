-- Each tool replaces its default model, effort, and permission mode with profiles: named
-- choices of the model, the effort, and the permission mode, and the ID of the default
-- profile. The upgrade makes no profile. A tool that had a default model, effort, or
-- permission mode thus starts with the defaults of its CLI. A preparation keeps its
-- choices. The upgrade keeps the order of the tools, the other values, and the settings
-- revision.
UPDATE settings SET data = json_set(data, '$.tools', json((
  SELECT json_group_array(json(tool)) FROM (
    SELECT json_set(json_remove(value, '$.model', '$.effort', '$.permission'),
      '$.profiles', json('[]'), '$.defaultProfile', '') AS tool
    FROM json_each(data, '$.tools') ORDER BY key)))) WHERE id=1;

-- Chat sessions add stored JSON: `chat` in the preparation of a draft, `chat` in the
-- settings, and `session.chat` in the saved plugin manifests. An earlier bbflow drops
-- these fields when it saves, so the new format makes it reject the database. The upgrade
-- changes no data.
SELECT 1;

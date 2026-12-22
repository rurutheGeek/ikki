-- The official Japanese title from the source, shown to people who use
-- Japanese. AniList rows already hold it as the original title.
ALTER TABLE metadata ADD COLUMN title_ja TEXT;
UPDATE metadata SET title_ja = original_title
 WHERE source = 'anilist' AND original_language = 'ja' AND coalesce(original_title,'') <> '';

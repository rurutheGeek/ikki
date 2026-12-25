-- Writes everything one Ryot user recorded as JSON that ikki can import, straight
-- from Ryot's PostgreSQL. It only reads. Made for Ryot 10.
--
--   docker exec -i ryot-db psql -U postgres -v user=NAME < ryot-export.sql > ryot.json
--
-- The file has the shape of Ryot's own export (history newest first, numbers as
-- strings, time spent in seconds). It adds what that export leaves out: "details" of
-- works and exercises entered by hand, reviews of collections, and units of measurements.
\set QUIET on
\set ON_ERROR_STOP on
\pset format unaligned
\pset tuples_only on
\pset pager off
\encoding UTF8
\if :{?user}
\else
  \set user ''
\endif

BEGIN TRANSACTION ISOLATION LEVEL REPEATABLE READ READ ONLY;
SET LOCAL TimeZone = 'UTC';
SET LOCAL client_min_messages = warning;
\o /dev/null
SELECT set_config('ikki.user', :'user', true);
\o
DO $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM "user" WHERE name = current_setting('ikki.user')) THEN
    RAISE EXCEPTION 'Ryot has no user "%". Pass -v user=NAME with one of: %',
      current_setting('ikki.user'), (SELECT string_agg(name, ', ' ORDER BY created_on) FROM "user");
  END IF;
END $$;

WITH me AS (
  SELECT id, name FROM "user" WHERE name = :'user'
),
-- the lists somebody owns or was invited to
lists AS (
  SELECT c.*, o.name AS owner_name FROM collection c JOIN "user" o ON o.id = c.user_id
  WHERE c.user_id = (SELECT id FROM me)
     OR EXISTS (SELECT 1 FROM user_to_entity x WHERE x.collection_id = c.id AND x.user_id = (SELECT id FROM me))
),
ratings AS (
  SELECT r.entity_lot, r.entity_id, json_agg(json_strip_nulls(json_build_object(
    'rating', r.rating::text,
    'show_season_number', r.show_extra_information->'season',
    'show_episode_number', r.show_extra_information->'episode',
    'anime_episode_number', r.anime_extra_information->'episode',
    'podcast_episode_number', r.podcast_extra_information->'episode',
    'manga_chapter_number', r.manga_extra_information->>'chapter',
    'review', json_build_object('text', r.text, 'spoiler', r.is_spoiler, 'date', r.posted_on, 'visibility', r.visibility),
    'comments', CASE WHEN jsonb_array_length(r.comments) > 0 THEN r.comments END
  )) ORDER BY r.posted_on DESC, r.id) AS items
  FROM review r WHERE r.user_id = (SELECT id FROM me) GROUP BY 1, 2
),
memberships AS (
  SELECT e.entity_lot, e.entity_id, json_agg(json_strip_nulls(json_build_object(
    'rank', e.rank::text, 'collection_id', l.id, 'collection_name', l.name, 'creator_user_id', l.user_id,
    'created_on', e.created_on, 'last_updated_on', e.last_updated_on, 'information', e.information
  )) ORDER BY e.last_updated_on DESC, e.id) AS items
  FROM collection_to_entity e JOIN lists l ON l.id = e.collection_id GROUP BY 1, 2
),
history AS (
  SELECT s.metadata_id, json_agg(json_strip_nulls(json_build_object(
    'state', s.state, 'progress', s.progress::text, 'started_on', s.started_on, 'ended_on', s.finished_on,
    'show_season_number', s.show_extra_information->'season',
    'show_episode_number', s.show_extra_information->'episode',
    'anime_episode_number', s.anime_extra_information->'episode',
    'podcast_episode_number', s.podcast_extra_information->'episode',
    'manga_volume_number', s.manga_extra_information->'volume',
    'manga_chapter_number', s.manga_extra_information->>'chapter',
    'manual_time_spent', s.manual_time_spent::text,
    'providers_consumed_on', s.providers_consumed_on
  )) ORDER BY s.last_updated_on DESC, s.id) AS items
  FROM seen s WHERE s.user_id = (SELECT id FROM me) GROUP BY 1
),
mine AS (
  SELECT entity_lot, entity_id, min(created_on) AS since FROM (
    SELECT entity_lot, entity_id, created_on FROM user_to_entity WHERE user_id = (SELECT id FROM me)
    UNION ALL SELECT entity_lot, entity_id, posted_on FROM review WHERE user_id = (SELECT id FROM me)
    UNION ALL SELECT 'metadata', metadata_id, last_updated_on FROM seen WHERE user_id = (SELECT id FROM me)
  ) x WHERE entity_lot IN ('metadata', 'metadata_group', 'person') GROUP BY 1, 2
),
-- a work entered by hand is known to nobody but this Ryot
by_hand AS (
  SELECT m.id, json_strip_nulls(json_build_object(
    'title', m.title, 'description', m.description, 'publish_year', m.publish_year, 'publish_date', m.publish_date,
    'production_status', m.production_status, 'original_language', m.original_language,
    'is_nsfw', m.is_nsfw, 'source_url', m.source_url, 'images', m.assets->'remote_images',
    'genres', (SELECT json_agg(g.name ORDER BY g.name) FROM metadata_to_genre x JOIN genre g ON g.id = x.genre_id WHERE x.metadata_id = m.id),
    'free_creators', (SELECT json_agg(json_build_object('name', c.name, 'role', c.role)) FROM (
      SELECT f->>'name' AS name, f->>'role' AS role
      FROM jsonb_array_elements(CASE WHEN jsonb_typeof(m.free_creators) = 'array' THEN m.free_creators ELSE '[]' END) f
      UNION SELECT p.name, x.role FROM metadata_to_person x JOIN person p ON p.id = x.person_id WHERE x.metadata_id = m.id
    ) c),
    'specifics', json_build_object(
      'episodes', m.anime_specifics->'episodes',
      'volumes', m.manga_specifics->'volumes',
      'chapters', (m.manga_specifics->>'chapters')::numeric,
      'pages', coalesce(m.book_specifics->'pages', m.comic_book_specifics->'page_count'),
      'runtime', coalesce((m.movie_specifics->>'runtime')::int, (m.audio_book_specifics->>'runtime')::int,
        round((m.music_specifics->>'duration')::numeric / 60)::int),
      'length', m.visual_novel_specifics->'length',
      'platforms', (SELECT json_agg(DISTINCT p->>'name') FROM jsonb_array_elements(
        CASE WHEN jsonb_typeof(m.video_game_specifics->'platform_releases') = 'array' THEN m.video_game_specifics->'platform_releases' ELSE '[]' END) p),
      'time_to_beat', CASE WHEN jsonb_typeof(m.video_game_specifics->'time_to_beat') = 'object' THEN json_build_object(
        'hastily', round((m.video_game_specifics->'time_to_beat'->>'hastily')::numeric / 60),
        'normally', round((m.video_game_specifics->'time_to_beat'->>'normally')::numeric / 60),
        'completely', round((m.video_game_specifics->'time_to_beat'->>'completely')::numeric / 60)) END,
      'seasons', (SELECT json_agg(json_build_object(
          'number', s->'season_number', 'name', s->'name', 'publish_date', s->'publish_date', 'image', s->'poster_images'->0,
          'episodes', (SELECT coalesce(json_agg(json_build_object(
              'number', e->'episode_number', 'name', e->'name', 'publish_date', e->'publish_date',
              'runtime', e->'runtime', 'overview', e->'overview', 'image', e->'poster_images'->0) ORDER BY i), '[]')
            FROM jsonb_array_elements(s->'episodes') WITH ORDINALITY y(e, i))) ORDER BY n)
        FROM jsonb_array_elements(CASE WHEN jsonb_typeof(m.show_specifics->'seasons') = 'array' THEN m.show_specifics->'seasons' ELSE '[]' END)
          WITH ORDINALITY x(s, n)),
      'podcast_episodes', (SELECT json_agg(json_build_object(
          'number', e->'number', 'id', e->'id', 'title', e->'title', 'publish_date', e->'publish_date',
          'runtime', e->'runtime', 'overview', e->'overview') ORDER BY i)
        FROM jsonb_array_elements(CASE WHEN jsonb_typeof(m.podcast_specifics->'episodes') = 'array' THEN m.podcast_specifics->'episodes' ELSE '[]' END)
          WITH ORDINALITY x(e, i)),
      'total_podcast_episodes', m.podcast_specifics->'total_episodes'
    ))) AS details
  FROM metadata m WHERE m.source = 'custom'
)
SELECT json_build_object(
  'collections', (SELECT coalesce(json_agg(json_strip_nulls(json_build_object(
      'id', l.id, 'name', l.name, 'description', l.description, 'information_template', l.information_template,
      'is_default', l.user_id = (SELECT id FROM me) AND l.name IN ('Watchlist', 'In Progress', 'Completed', 'Monitoring', 'Owned', 'Reminders', 'Custom'),
      'count', (SELECT count(*) FROM collection_to_entity e WHERE e.collection_id = l.id),
      'creator', json_build_object('id', l.user_id, 'name', l.owner_name),
      'collaborators', '[]'::json,
      'reviews', (SELECT items FROM ratings WHERE entity_lot = 'collection' AND entity_id = l.id)
    )) ORDER BY l.created_on, l.id), '[]') FROM lists l),
  'metadata', (SELECT coalesce(json_agg(json_strip_nulls(json_build_object(
      'lot', m.lot, 'source', m.source, 'identifier', m.identifier, 'source_id', m.title,
      'seen_history', coalesce(h.items, '[]'), 'reviews', coalesce(r.items, '[]'), 'collections', coalesce(c.items, '[]'),
      'details', d.details
    )) ORDER BY e.since, m.id), '[]')
    FROM mine e JOIN metadata m ON m.id = e.entity_id
    LEFT JOIN history h ON h.metadata_id = m.id
    LEFT JOIN ratings r ON r.entity_lot = 'metadata' AND r.entity_id = m.id
    LEFT JOIN memberships c ON c.entity_lot = 'metadata' AND c.entity_id = m.id
    LEFT JOIN by_hand d ON d.id = m.id
    WHERE e.entity_lot = 'metadata'),
  'metadata_groups', (SELECT coalesce(json_agg(json_build_object(
      'title', g.title, 'lot', g.lot, 'source', g.source, 'identifier', g.identifier,
      'reviews', coalesce(r.items, '[]'), 'collections', coalesce(c.items, '[]')
    ) ORDER BY e.since, g.id), '[]')
    FROM mine e JOIN metadata_group g ON g.id = e.entity_id
    LEFT JOIN ratings r ON r.entity_lot = 'metadata_group' AND r.entity_id = g.id
    LEFT JOIN memberships c ON c.entity_lot = 'metadata_group' AND c.entity_id = g.id
    WHERE e.entity_lot = 'metadata_group'),
  'people', (SELECT coalesce(json_agg(json_build_object(
      'name', p.name, 'source', p.source, 'identifier', p.identifier,
      'reviews', coalesce(r.items, '[]'), 'collections', coalesce(c.items, '[]')
    ) ORDER BY e.since, p.id), '[]')
    FROM mine e JOIN person p ON p.id = e.entity_id
    LEFT JOIN ratings r ON r.entity_lot = 'person' AND r.entity_id = p.id
    LEFT JOIN memberships c ON c.entity_lot = 'person' AND c.entity_id = p.id
    WHERE e.entity_lot = 'person'),
  'workouts', (SELECT coalesce(json_agg(json_build_object(
      'details', jsonb_strip_nulls(to_jsonb(w) - 'user_id'), 'collections', coalesce(c.items, '[]')) ORDER BY w.end_time DESC, w.id), '[]')
    FROM workout w LEFT JOIN memberships c ON c.entity_lot = 'workout' AND c.entity_id = w.id
    WHERE w.user_id = (SELECT id FROM me)),
  'workout_templates', (SELECT coalesce(json_agg(json_build_object(
      'details', jsonb_strip_nulls(to_jsonb(w) - 'user_id'), 'collections', coalesce(c.items, '[]')) ORDER BY w.created_on DESC, w.id), '[]')
    FROM workout_template w LEFT JOIN memberships c ON c.entity_lot = 'workout_template' AND c.entity_id = w.id
    WHERE w.user_id = (SELECT id FROM me)),
  'measurements', (SELECT coalesce(json_agg(json_strip_nulls(json_build_object(
      'timestamp', u.timestamp, 'name', u.name, 'comment', u.comment, 'information', u.information,
      'units', (SELECT json_object_agg(s->>'name', s->>'unit') FROM "user" p, jsonb_array_elements(
          CASE WHEN jsonb_typeof(p.preferences->'fitness'->'measurements'->'statistics') = 'array' THEN p.preferences->'fitness'->'measurements'->'statistics' ELSE '[]' END) s
        WHERE p.id = u.user_id AND s->>'unit' <> ''
          AND u.information->'statistics' @> jsonb_build_array(jsonb_build_object('name', s->>'name')))
    )) ORDER BY u.timestamp), '[]')
    FROM user_measurement u WHERE u.user_id = (SELECT id FROM me)),
  'exercises', (SELECT coalesce(json_agg(json_strip_nulls(json_build_object(
      'id', x.id, 'name', x.name, 'reviews', coalesce(r.items, '[]'), 'collections', coalesce(c.items, '[]'),
      'details', CASE WHEN x.source = 'custom' THEN json_build_object('lot', x.lot, 'level', x.level, 'force', x.force, 'mechanic', x.mechanic,
        'equipment', x.equipment, 'muscles', x.muscles, 'instructions', x.instructions, 'images', x.assets->'remote_images') END
    )) ORDER BY x.id), '[]')
    FROM exercise x
    LEFT JOIN ratings r ON r.entity_lot = 'exercise' AND r.entity_id = x.id
    LEFT JOIN memberships c ON c.entity_lot = 'exercise' AND c.entity_id = x.id
    WHERE r.items IS NOT NULL OR c.items IS NOT NULL OR x.created_by_user_id = (SELECT id FROM me))
);
COMMIT;

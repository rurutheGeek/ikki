-- Works on hold no longer belong to the built-in In Progress collection.
DELETE FROM collection_entity
WHERE entity_lot = 'metadata'
  AND collection_id IN (SELECT id FROM collection WHERE system_name = 'in_progress')
  AND 'on_a_hold' = (SELECT s.state FROM seen s JOIN collection c ON c.user_id = s.user_id
                     WHERE c.id = collection_entity.collection_id AND s.metadata_id = collection_entity.entity_id
                     ORDER BY s.last_updated_on DESC LIMIT 1);

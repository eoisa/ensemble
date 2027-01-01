-- Project only the thread key. Keep the historical event and its original
-- sequence intact. The policy on the underlying event still applies.
ALTER TABLE ensemble.events ADD COLUMN inspection_topic text GENERATED ALWAYS AS (
 CASE WHEN mission='' AND data ? 'private' AND data->>'kind'='private.inspected'
 THEN data->>'subject' END
) STORED;
CREATE INDEX thread_inspections ON ensemble.events(inspection_topic,tenant,space,seq DESC)
 WHERE inspection_topic IS NOT NULL;

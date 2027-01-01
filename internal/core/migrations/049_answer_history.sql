-- Equality on JSON paths under forced RLS may be evaluated only after
-- reading every visible message. Project search keys from the immutable
-- record. No application write can set or disagree with these columns.
ALTER TABLE ensemble.messages
 ADD COLUMN message_revision int GENERATED ALWAYS AS ((data->>'revision')::int) STORED,
 ADD COLUMN message_kind text GENERATED ALWAYS AS (data->>'kind') STORED,
 ADD COLUMN is_answer boolean GENERATED ALWAYS AS ((data->>'kind')='answer') STORED,
 ADD COLUMN answer_actor text GENERATED ALWAYS AS (data->>'askedBy') STORED,
 ADD COLUMN answer_position bigint GENERATED ALWAYS AS ((data->'checkpoint'->>'position')::bigint) STORED;

-- One independent sequence per operator and mission revision. Historical
-- replies without checkpoints still appear in the conversation.
CREATE UNIQUE INDEX answer_history ON ensemble.messages
 (tenant,space,mission,message_revision,answer_actor,answer_position DESC)
 WHERE message_kind='answer' AND answer_position IS NOT NULL;
CREATE INDEX question_limit ON ensemble.messages(tenant,space,mission,logged_at DESC)
 WHERE message_kind='question';
CREATE INDEX worker_messages ON ensemble.messages(tenant,space,mission,message_revision,logged_at DESC,id)
 WHERE message_kind NOT IN ('question','answer');

-- The original shared table template indexed an absent "state" on
-- messages. That low-cardinality path can displace an ID probe before
-- the first ANALYZE. The page key already covers mission lookups.
DROP INDEX ensemble.messages_by_mission;
DROP INDEX ensemble.message_page;
CREATE INDEX message_page ON ensemble.messages(mission,tenant,space,logged_at DESC,is_answer DESC,id DESC)
 WHERE mission IS NOT NULL;

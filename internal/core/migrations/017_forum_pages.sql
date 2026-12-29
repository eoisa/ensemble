-- Stable per-workspace cursors use the original acceptance timestamp. Older
-- rows predate the server-side rate counters. Backfill once under the
-- migration lock without changing post text or membership.
ALTER TABLE isa.threads NO FORCE ROW LEVEL SECURITY;
UPDATE isa.threads SET accepted_at=(data->>'created')::timestamptz WHERE accepted_at IS NULL;
ALTER TABLE isa.threads ALTER COLUMN accepted_at SET NOT NULL;
ALTER TABLE isa.threads FORCE ROW LEVEL SECURITY;
ALTER TABLE isa.posts NO FORCE ROW LEVEL SECURITY;
UPDATE isa.posts SET accepted_at=(data->>'created')::timestamptz WHERE accepted_at IS NULL;
ALTER TABLE isa.posts ALTER COLUMN accepted_at SET NOT NULL;
ALTER TABLE isa.posts FORCE ROW LEVEL SECURITY;
CREATE INDEX forum_topics ON isa.threads(tenant,space,accepted_at DESC,id DESC);
CREATE INDEX forum_messages ON isa.posts(tenant,space,(data->>'thread'),accepted_at DESC,id DESC);

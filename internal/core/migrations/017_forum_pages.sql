-- Stable per-workspace cursors use the original acceptance timestamp. Older
-- rows predate the server-side rate counters. Backfill once under the
-- migration lock without changing post text or membership.
ALTER TABLE ensemble.threads NO FORCE ROW LEVEL SECURITY;
UPDATE ensemble.threads SET accepted_at=(data->>'created')::timestamptz WHERE accepted_at IS NULL;
ALTER TABLE ensemble.threads ALTER COLUMN accepted_at SET NOT NULL;
ALTER TABLE ensemble.threads FORCE ROW LEVEL SECURITY;
ALTER TABLE ensemble.posts NO FORCE ROW LEVEL SECURITY;
UPDATE ensemble.posts SET accepted_at=(data->>'created')::timestamptz WHERE accepted_at IS NULL;
ALTER TABLE ensemble.posts ALTER COLUMN accepted_at SET NOT NULL;
ALTER TABLE ensemble.posts FORCE ROW LEVEL SECURITY;
CREATE INDEX forum_topics ON ensemble.threads(tenant,space,accepted_at DESC,id DESC);
CREATE INDEX forum_messages ON ensemble.posts(tenant,space,(data->>'thread'),accepted_at DESC,id DESC);

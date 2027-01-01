-- Add stable keys for bounded mission reads. Payloads and the original
-- append-only event sequence stay intact. The owner performs the backfill
-- while the migration transaction holds an exclusive table lock.
ALTER TABLE ensemble.events NO FORCE ROW LEVEL SECURITY;
ALTER TABLE ensemble.events ADD COLUMN public_seq bigint;
WITH ord AS (
 SELECT tenant,space,seq,row_number() OVER (PARTITION BY tenant,space ORDER BY seq) AS n
 FROM ensemble.events WHERE NOT (data ? 'private')
)
UPDATE ensemble.events e SET public_seq=ord.n FROM ord
 WHERE (e.tenant,e.space,e.seq)=(ord.tenant,ord.space,ord.seq);
ALTER TABLE ensemble.events FORCE ROW LEVEL SECURITY;
CREATE UNIQUE INDEX public_sequence ON ensemble.events(tenant,space,public_seq) WHERE public_seq IS NOT NULL;
CREATE FUNCTION ensemble.event_public_sequence() RETURNS trigger LANGUAGE plpgsql
 SET search_path = pg_catalog, ensemble AS $$
BEGIN
 IF NOT (NEW.data ? 'private') THEN
   SELECT public_cursor-(cursor-NEW.seq) INTO STRICT NEW.public_seq
     FROM ensemble.workspaces WHERE tenant=NEW.tenant AND space=NEW.space;
 ELSE
   NEW.public_seq:=NULL;
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER event_public_sequence BEFORE INSERT ON ensemble.events
 FOR EACH ROW EXECUTE FUNCTION ensemble.event_public_sequence();

ALTER TABLE ensemble.artifacts NO FORCE ROW LEVEL SECURITY;
ALTER TABLE ensemble.artifacts ADD COLUMN logged_at timestamptz;
UPDATE ensemble.artifacts SET logged_at=(data->>'created')::timestamptz;
ALTER TABLE ensemble.artifacts ALTER COLUMN logged_at SET NOT NULL;
ALTER TABLE ensemble.artifacts FORCE ROW LEVEL SECURITY;
ALTER TABLE ensemble.messages NO FORCE ROW LEVEL SECURITY;
ALTER TABLE ensemble.messages ADD COLUMN logged_at timestamptz;
UPDATE ensemble.messages SET logged_at=(data->>'at')::timestamptz;
ALTER TABLE ensemble.messages ALTER COLUMN logged_at SET NOT NULL;
ALTER TABLE ensemble.messages FORCE ROW LEVEL SECURITY;
CREATE FUNCTION ensemble.record_time() RETURNS trigger LANGUAGE plpgsql
 SET search_path = pg_catalog, ensemble AS $$
BEGIN
 NEW.logged_at:=(NEW.data->>TG_ARGV[0])::timestamptz;
 RETURN NEW;
END $$;
CREATE TRIGGER artifact_time BEFORE INSERT ON ensemble.artifacts
 FOR EACH ROW EXECUTE FUNCTION ensemble.record_time('created');
CREATE TRIGGER message_time BEFORE INSERT ON ensemble.messages
 FOR EACH ROW EXECUTE FUNCTION ensemble.record_time('at');
CREATE INDEX artifact_page ON ensemble.artifacts(tenant,space,mission,((data->>'revision')::int),logged_at DESC,id DESC);
CREATE INDEX recent_evidence ON ensemble.artifacts(tenant,space,mission,((data->>'revision')::int),
 ((data->>'kind') IN ('patch','verdict')) DESC,logged_at DESC,id);
CREATE INDEX message_page ON ensemble.messages(tenant,space,mission,logged_at DESC,((data->>'kind')='answer') DESC,id DESC);
CREATE INDEX task_state_page ON ensemble.tasks(tenant,space,mission,((data->>'revision')::int),(data->>'state'),assigned_at,id);
CREATE INDEX expense_priority ON ensemble.expenses(tenant,space,mission,((data->>'state')='unknown') DESC,reserved_at DESC,id DESC);

-- Add stable keys for bounded mission reads. Payloads and the original
-- append-only event sequence stay intact. The owner performs the backfill
-- while the migration transaction holds an exclusive table lock.
ALTER TABLE isa.events NO FORCE ROW LEVEL SECURITY;
ALTER TABLE isa.events ADD COLUMN public_seq bigint;
WITH ord AS (
 SELECT tenant,space,seq,row_number() OVER (PARTITION BY tenant,space ORDER BY seq) AS n
 FROM isa.events WHERE NOT (data ? 'private')
)
UPDATE isa.events e SET public_seq=ord.n FROM ord
 WHERE (e.tenant,e.space,e.seq)=(ord.tenant,ord.space,ord.seq);
ALTER TABLE isa.events FORCE ROW LEVEL SECURITY;
CREATE UNIQUE INDEX public_sequence ON isa.events(tenant,space,public_seq) WHERE public_seq IS NOT NULL;
CREATE FUNCTION isa.event_public_sequence() RETURNS trigger LANGUAGE plpgsql
 SET search_path = pg_catalog, isa AS $$
BEGIN
 IF NOT (NEW.data ? 'private') THEN
   SELECT public_cursor-(cursor-NEW.seq) INTO STRICT NEW.public_seq
     FROM isa.workspaces WHERE tenant=NEW.tenant AND space=NEW.space;
 ELSE
   NEW.public_seq:=NULL;
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER event_public_sequence BEFORE INSERT ON isa.events
 FOR EACH ROW EXECUTE FUNCTION isa.event_public_sequence();

ALTER TABLE isa.artifacts NO FORCE ROW LEVEL SECURITY;
ALTER TABLE isa.artifacts ADD COLUMN logged_at timestamptz;
UPDATE isa.artifacts SET logged_at=(data->>'created')::timestamptz;
ALTER TABLE isa.artifacts ALTER COLUMN logged_at SET NOT NULL;
ALTER TABLE isa.artifacts FORCE ROW LEVEL SECURITY;
ALTER TABLE isa.messages NO FORCE ROW LEVEL SECURITY;
ALTER TABLE isa.messages ADD COLUMN logged_at timestamptz;
UPDATE isa.messages SET logged_at=(data->>'at')::timestamptz;
ALTER TABLE isa.messages ALTER COLUMN logged_at SET NOT NULL;
ALTER TABLE isa.messages FORCE ROW LEVEL SECURITY;
CREATE FUNCTION isa.record_time() RETURNS trigger LANGUAGE plpgsql
 SET search_path = pg_catalog, isa AS $$
BEGIN
 NEW.logged_at:=(NEW.data->>TG_ARGV[0])::timestamptz;
 RETURN NEW;
END $$;
CREATE TRIGGER artifact_time BEFORE INSERT ON isa.artifacts
 FOR EACH ROW EXECUTE FUNCTION isa.record_time('created');
CREATE TRIGGER message_time BEFORE INSERT ON isa.messages
 FOR EACH ROW EXECUTE FUNCTION isa.record_time('at');
CREATE INDEX artifact_page ON isa.artifacts(tenant,space,mission,((data->>'revision')::int),logged_at DESC,id DESC);
CREATE INDEX recent_evidence ON isa.artifacts(tenant,space,mission,((data->>'revision')::int),
 ((data->>'kind') IN ('patch','verdict')) DESC,logged_at DESC,id);
CREATE INDEX message_page ON isa.messages(tenant,space,mission,logged_at DESC,((data->>'kind')='answer') DESC,id DESC);
CREATE INDEX task_state_page ON isa.tasks(tenant,space,mission,((data->>'revision')::int),(data->>'state'),assigned_at,id);
CREATE INDEX expense_priority ON isa.expenses(tenant,space,mission,((data->>'state')='unknown') DESC,reserved_at DESC,id DESC);

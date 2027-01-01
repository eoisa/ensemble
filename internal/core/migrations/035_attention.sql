-- Project the owner's queue without reading every mission, charge or
-- decision on refresh. This is a read model. It confers no authority.
CREATE TABLE ensemble.owner_attention (
 tenant text NOT NULL, space text NOT NULL, mission text NOT NULL, owner_id text NOT NULL,
 opened_at timestamptz NOT NULL, state text NOT NULL, due_at timestamptz,
 bills bigint NOT NULL DEFAULT 0 CHECK(bills>=0),
 bill_limit bigint NOT NULL DEFAULT 0 CHECK(bill_limit>=0),
 writes bigint NOT NULL DEFAULT 0 CHECK(writes>=0),
 priority integer GENERATED ALWAYS AS (
   CASE WHEN bills>0 OR writes>0 THEN 1
        WHEN state IN ('partial','blocked','failed') THEN 2
        WHEN state='paused' THEN 3 ELSE 0 END
 ) STORED,
 PRIMARY KEY (tenant,space,mission),
 FOREIGN KEY (tenant,space,mission) REFERENCES ensemble.missions
);

-- The migration runs under the exclusive schema lock. Temporarily let
-- the owner see every workspace, keeping RLS enabled for runtime roles.
ALTER TABLE ensemble.missions NO FORCE ROW LEVEL SECURITY;
ALTER TABLE ensemble.expenses NO FORCE ROW LEVEL SECURITY;
ALTER TABLE ensemble.effects NO FORCE ROW LEVEL SECURITY;
ALTER TABLE ensemble.decisions NO FORCE ROW LEVEL SECURITY;
WITH costs AS (
 SELECT tenant,space,mission,count(*) AS bills,sum((data->>'reserved')::bigint) AS bill_limit
 FROM ensemble.expenses WHERE unresolved GROUP BY 1,2,3
), remote AS (
 SELECT tenant,space,mission,count(*) AS writes
 FROM ensemble.effects WHERE data->>'state'='unknown' GROUP BY 1,2,3
), requests AS (
 SELECT d.tenant,d.space,d.mission,
        max(least((d.data->>'expires')::timestamptz,(m.data->>'expires')::timestamptz)) AS due_at
 FROM ensemble.decisions d JOIN ensemble.missions m ON (d.tenant,d.space,d.mission)=(m.tenant,m.space,m.id)
 WHERE d.data->>'state'='pending' AND m.data->>'state' NOT IN ('delivered','failed','archived','cancelled')
   AND d.data->>'revision'=m.data->>'revision' AND d.data->>'generation'=m.data->>'generation'
 GROUP BY 1,2,3
)
INSERT INTO ensemble.owner_attention(tenant,space,mission,owner_id,opened_at,state,due_at,bills,bill_limit,writes)
 SELECT m.tenant,m.space,m.id,coalesce(m.data->>'owner',''),
   coalesce((m.data->>'created')::timestamptz,now()),coalesce(m.data->>'state',''),r.due_at,
   coalesce(c.bills,0),coalesce(c.bill_limit,0),coalesce(e.writes,0)
 FROM ensemble.missions m
 LEFT JOIN costs c ON (c.tenant,c.space,c.mission)=(m.tenant,m.space,m.id)
 LEFT JOIN remote e ON (e.tenant,e.space,e.mission)=(m.tenant,m.space,m.id)
 LEFT JOIN requests r ON (r.tenant,r.space,r.mission)=(m.tenant,m.space,m.id);
ALTER TABLE ensemble.missions FORCE ROW LEVEL SECURITY;
ALTER TABLE ensemble.expenses FORCE ROW LEVEL SECURITY;
ALTER TABLE ensemble.effects FORCE ROW LEVEL SECURITY;
ALTER TABLE ensemble.decisions FORCE ROW LEVEL SECURITY;

ALTER TABLE ensemble.owner_attention ENABLE ROW LEVEL SECURITY;
ALTER TABLE ensemble.owner_attention FORCE ROW LEVEL SECURITY;
CREATE POLICY workspace_boundary ON ensemble.owner_attention
 USING (tenant=current_setting('ensemble.tenant', true) AND space=current_setting('ensemble.space', true))
 WITH CHECK (tenant=current_setting('ensemble.tenant', true) AND space=current_setting('ensemble.space', true));
CREATE POLICY pool_boundary ON ensemble.owner_attention AS RESTRICTIVE TO ensemble_runtime
 USING (session_user='ensemble_runtime' OR (tenant,space) IN (SELECT tenant,space FROM ensemble.pool_logins))
 WITH CHECK (session_user='ensemble_runtime' OR (tenant,space) IN (SELECT tenant,space FROM ensemble.pool_logins));
GRANT SELECT, INSERT, UPDATE(owner_id,state,due_at,bills,bill_limit,writes) ON ensemble.owner_attention TO ensemble_runtime;

CREATE INDEX attention_urgent ON ensemble.owner_attention(tenant,space,owner_id,priority,opened_at,mission)
 WHERE priority IN (1,2);
CREATE INDEX attention_approval ON ensemble.owner_attention(tenant,space,owner_id,due_at,mission)
 WHERE priority IN (0,3) AND due_at IS NOT NULL;
CREATE INDEX attention_paused ON ensemble.owner_attention(tenant,space,owner_id,(coalesce(due_at,opened_at)),mission)
 WHERE priority=3;
CREATE INDEX attention_pending ON ensemble.decisions(tenant,space,mission)
 WHERE data->>'state'='pending';

CREATE FUNCTION ensemble.attention_mission() RETURNS trigger LANGUAGE plpgsql
 SET search_path = pg_catalog, ensemble AS $$
BEGIN
 IF TG_OP='INSERT' THEN
   INSERT INTO ensemble.owner_attention(tenant,space,mission,owner_id,opened_at,state)
    VALUES (NEW.tenant,NEW.space,NEW.id,coalesce(NEW.data->>'owner',''),
       coalesce((NEW.data->>'created')::timestamptz,now()),coalesce(NEW.data->>'state',''));
 ELSE
   UPDATE ensemble.owner_attention SET owner_id=coalesce(NEW.data->>'owner',''),state=coalesce(NEW.data->>'state',''),
      due_at=CASE WHEN NEW.data->>'state' IN ('delivered','failed','archived','cancelled')
               OR (NEW.data->>'revision',NEW.data->>'generation',NEW.data->>'owner') IS DISTINCT FROM
                  (OLD.data->>'revision',OLD.data->>'generation',OLD.data->>'owner') THEN NULL
               WHEN due_at IS NOT NULL THEN least(due_at,(NEW.data->>'expires')::timestamptz) END
    WHERE (tenant,space,mission)=(NEW.tenant,NEW.space,NEW.id);
 END IF;
 RETURN NULL;
END $$;
CREATE TRIGGER attention_open AFTER INSERT ON ensemble.missions
 FOR EACH ROW EXECUTE FUNCTION ensemble.attention_mission();
CREATE TRIGGER attention_change AFTER UPDATE ON ensemble.missions FOR EACH ROW
 WHEN ((OLD.data->>'owner',OLD.data->>'state',OLD.data->>'generation',OLD.data->>'revision',OLD.data->>'expires')
    IS DISTINCT FROM
       (NEW.data->>'owner',NEW.data->>'state',NEW.data->>'generation',NEW.data->>'revision',NEW.data->>'expires'))
 EXECUTE FUNCTION ensemble.attention_mission();

-- The final outstanding deadline suffices for deciding membership. Read
-- the actual proposals and revalidate every digest in the mission itself.
CREATE FUNCTION ensemble.attention_decisions() RETURNS trigger LANGUAGE plpgsql
 SET search_path = pg_catalog, ensemble AS $$
BEGIN
 IF NOT EXISTS (SELECT 1 FROM touched) THEN RETURN NULL; END IF;
 UPDATE ensemble.owner_attention a SET due_at=(
   SELECT max(least((d.data->>'expires')::timestamptz,(m.data->>'expires')::timestamptz))
   FROM ensemble.decisions d
   WHERE (d.tenant,d.space,d.mission)=(m.tenant,m.space,m.id)
     AND d.data->>'state'='pending' AND m.data->>'state' NOT IN ('delivered','failed','archived','cancelled')
     AND d.data->>'revision'=m.data->>'revision' AND d.data->>'generation'=m.data->>'generation')
 FROM (SELECT DISTINCT tenant,space,mission FROM touched) t
 JOIN ensemble.missions m ON (t.tenant,t.space,t.mission)=(m.tenant,m.space,m.id)
 WHERE (a.tenant,a.space,a.mission)=(t.tenant,t.space,t.mission);
 RETURN NULL;
END $$;
CREATE TRIGGER attention_request AFTER INSERT ON ensemble.decisions REFERENCING NEW TABLE AS touched
 FOR EACH STATEMENT EXECUTE FUNCTION ensemble.attention_decisions();
CREATE TRIGGER attention_reply AFTER UPDATE ON ensemble.decisions REFERENCING NEW TABLE AS touched
 FOR EACH STATEMENT EXECUTE FUNCTION ensemble.attention_decisions();

CREATE FUNCTION ensemble.attention_effect() RETURNS trigger LANGUAGE plpgsql
 SET search_path = pg_catalog, ensemble AS $$
DECLARE n integer := 0;
BEGIN
 IF TG_OP='UPDATE' AND OLD.data->>'state'='unknown' THEN n := n-1; END IF;
 IF NEW.data->>'state'='unknown' THEN n := n+1; END IF;
 IF n<>0 THEN
   UPDATE ensemble.owner_attention SET writes=writes+n WHERE (tenant,space,mission)=(NEW.tenant,NEW.space,NEW.mission);
 END IF;
 RETURN NULL;
END $$;
CREATE TRIGGER attention_effect AFTER INSERT OR UPDATE ON ensemble.effects
 FOR EACH ROW EXECUTE FUNCTION ensemble.attention_effect();

-- One aggregate delta per mission even when a large batch loses its
-- lease together. Healthy turns never update the attention projection.
CREATE FUNCTION ensemble.attention_new_bills() RETURNS trigger LANGUAGE plpgsql
 SET search_path = pg_catalog, ensemble AS $$
BEGIN
 IF NOT EXISTS (SELECT 1 FROM written WHERE unresolved) THEN RETURN NULL; END IF;
 UPDATE ensemble.owner_attention a SET bills=bills+s.n,bill_limit=bill_limit+s.cap
 FROM (SELECT tenant,space,mission,count(*) AS n,sum((data->>'reserved')::bigint) AS cap
       FROM written WHERE unresolved GROUP BY 1,2,3) s
 WHERE (a.tenant,a.space,a.mission)=(s.tenant,s.space,s.mission);
 RETURN NULL;
END $$;
CREATE FUNCTION ensemble.attention_bills() RETURNS trigger LANGUAGE plpgsql
 SET search_path = pg_catalog, ensemble AS $$
BEGIN
 IF NOT EXISTS (SELECT 1 FROM replaced WHERE unresolved)
    AND NOT EXISTS (SELECT 1 FROM written WHERE unresolved) THEN RETURN NULL; END IF;
 WITH shifts AS (
   SELECT tenant,space,mission,-1 AS n,-(data->>'reserved')::bigint AS cap FROM replaced WHERE unresolved
   UNION ALL
   SELECT tenant,space,mission,1,(data->>'reserved')::bigint FROM written WHERE unresolved
 ), delta AS (
   SELECT tenant,space,mission,sum(n) AS n,sum(cap) AS cap FROM shifts GROUP BY 1,2,3
 )
 UPDATE ensemble.owner_attention a SET bills=bills+s.n,bill_limit=bill_limit+s.cap
 FROM delta s WHERE (a.tenant,a.space,a.mission)=(s.tenant,s.space,s.mission);
 RETURN NULL;
END $$;
CREATE TRIGGER attention_new_bills AFTER INSERT ON ensemble.expenses REFERENCING NEW TABLE AS written
 FOR EACH STATEMENT EXECUTE FUNCTION ensemble.attention_new_bills();
CREATE TRIGGER attention_bills AFTER UPDATE ON ensemble.expenses REFERENCING OLD TABLE AS replaced NEW TABLE AS written
 FOR EACH STATEMENT EXECUTE FUNCTION ensemble.attention_bills();

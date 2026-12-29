-- Backfill inside the migration's exclusive transaction. The schema owner
-- must see all tenants here. RLS stays enabled for the runtime throughout.
ALTER TABLE isa.tasks NO FORCE ROW LEVEL SECURITY;
ALTER TABLE isa.tasks ADD COLUMN ready_at timestamptz;
ALTER TABLE isa.tasks ADD COLUMN lease_end timestamptz;
ALTER TABLE isa.tasks ADD COLUMN assigned_at timestamptz;

CREATE FUNCTION isa.task_times() RETURNS trigger LANGUAGE plpgsql
 SET search_path = pg_catalog, isa AS $$
BEGIN
 IF TG_OP='UPDATE' AND (OLD.tenant,OLD.space,OLD.mission,OLD.id,OLD.data->>'revision')
      IS DISTINCT FROM (NEW.tenant,NEW.space,NEW.mission,NEW.id,NEW.data->>'revision') THEN
   RAISE EXCEPTION 'task identity and revision are immutable';
 END IF;
 NEW.ready_at := (NEW.data->>'readyAt')::timestamptz;
 NEW.lease_end := (NEW.data->>'until')::timestamptz;
 NEW.assigned_at := (NEW.data->>'created')::timestamptz;
 RETURN NEW;
END $$;
CREATE TRIGGER task_times BEFORE INSERT OR UPDATE ON isa.tasks
 FOR EACH ROW EXECUTE FUNCTION isa.task_times();
UPDATE isa.tasks SET ready_at=NULL;
ALTER TABLE isa.tasks ALTER COLUMN ready_at SET NOT NULL;
ALTER TABLE isa.tasks ALTER COLUMN lease_end SET NOT NULL;
ALTER TABLE isa.tasks ALTER COLUMN assigned_at SET NOT NULL;
DROP INDEX isa.task_lease;
CREATE INDEX expiring_leases ON isa.tasks(tenant,space,mission,lease_end)
 WHERE data->>'state'='running';
CREATE INDEX queued_tasks ON isa.tasks(tenant,space,mission,((data->>'revision')::int),
 ((data->>'role')='verifier') DESC,ready_at,id) WHERE data->>'state'='ready';
CREATE INDEX task_children ON isa.tasks(tenant,space,mission,(data->>'parent'),id);
CREATE INDEX task_page ON isa.tasks(tenant,space,mission,((data->>'revision')::int),assigned_at,id);

CREATE TABLE isa.task_counts (
 tenant text NOT NULL,space text NOT NULL,mission text NOT NULL,revision int NOT NULL,
 total bigint NOT NULL, leased bigint NOT NULL, ready bigint NOT NULL, accepted bigint NOT NULL,
 PRIMARY KEY(tenant,space,mission,revision),
 FOREIGN KEY(tenant,space,mission) REFERENCES isa.missions,
 CHECK (leased>=0 AND ready>=0 AND accepted>=0 AND total>=leased+ready+accepted)
);
CREATE INDEX mission_leases ON isa.task_counts(tenant,space,mission) WHERE leased>0;
INSERT INTO isa.task_counts
 SELECT tenant,space,mission,(data->>'revision')::int,count(*),
    count(*) FILTER(WHERE data->>'state'='running'),
    count(*) FILTER(WHERE data->>'state'='ready'),
    count(*) FILTER(WHERE data->>'state'='accepted')
 FROM isa.tasks GROUP BY 1,2,3,4;
ALTER TABLE isa.tasks FORCE ROW LEVEL SECURITY;
ALTER TABLE isa.task_counts ENABLE ROW LEVEL SECURITY;
ALTER TABLE isa.task_counts FORCE ROW LEVEL SECURITY;
CREATE POLICY workspace_boundary ON isa.task_counts
 USING (tenant=current_setting('isa.tenant', true) AND space=current_setting('isa.space', true))
 WITH CHECK (tenant=current_setting('isa.tenant', true) AND space=current_setting('isa.space', true));
GRANT SELECT, INSERT, UPDATE ON isa.task_counts TO isa_runtime;

-- Statement transitions keep a bulk stop proportional to the affected rows.
-- Aggregate deltas once per mission, including writes through ON CONFLICT.
CREATE FUNCTION isa.count_task_inserts() RETURNS trigger LANGUAGE plpgsql
 SET search_path = pg_catalog, isa AS $$
BEGIN
 INSERT INTO isa.task_counts AS c
   SELECT tenant,space,mission,(data->>'revision')::int,count(*),
     count(*) FILTER(WHERE data->>'state'='running'),
     count(*) FILTER(WHERE data->>'state'='ready'),
     count(*) FILTER(WHERE data->>'state'='accepted')
   FROM inserted GROUP BY 1,2,3,4
 ON CONFLICT (tenant,space,mission,revision) DO UPDATE SET
   total=c.total+excluded.total, leased=c.leased+excluded.leased,
   ready=c.ready+excluded.ready, accepted=c.accepted+excluded.accepted;
 RETURN NULL;
END $$;

CREATE FUNCTION isa.count_task_updates() RETURNS trigger LANGUAGE plpgsql
 SET search_path = pg_catalog, isa AS $$
BEGIN
 IF NOT EXISTS (SELECT 1 FROM replaced) THEN RETURN NULL; END IF;
 WITH shifts AS (
   SELECT tenant,space,mission,(data->>'revision')::int AS rev,data->>'state' AS status,-1 AS n FROM replaced
   UNION ALL
   SELECT tenant,space,mission,(data->>'revision')::int,data->>'state',1 FROM written
 ), delta AS (
   SELECT tenant,space,mission,rev,
     coalesce(sum(n) FILTER(WHERE status='running'),0) AS leased,
     coalesce(sum(n) FILTER(WHERE status='ready'),0) AS ready,
     coalesce(sum(n) FILTER(WHERE status='accepted'),0) AS accepted
    FROM shifts GROUP BY 1,2,3,4
 )
 UPDATE isa.task_counts c SET leased=c.leased+d.leased, ready=c.ready+d.ready,
   accepted=c.accepted+d.accepted FROM delta d
 WHERE (c.tenant,c.space,c.mission,c.revision)=(d.tenant,d.space,d.mission,d.rev)
   AND (d.leased<>0 OR d.ready<>0 OR d.accepted<>0);
 RETURN NULL;
END $$;
CREATE TRIGGER count_task_inserts AFTER INSERT ON isa.tasks
 REFERENCING NEW TABLE AS inserted FOR EACH STATEMENT EXECUTE FUNCTION isa.count_task_inserts();
CREATE TRIGGER count_task_updates AFTER UPDATE ON isa.tasks
 REFERENCING OLD TABLE AS replaced NEW TABLE AS written FOR EACH STATEMENT EXECUTE FUNCTION isa.count_task_updates();

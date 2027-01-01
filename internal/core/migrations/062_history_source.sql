-- Project only a visible source. The read path rechecks the mission,
-- including on cursor lookup, before returning a row.
ALTER TABLE ensemble.owner_attention ADD COLUMN source_id text NOT NULL DEFAULT '';
ALTER TABLE ensemble.owner_attention NO FORCE ROW LEVEL SECURITY;
ALTER TABLE ensemble.missions NO FORCE ROW LEVEL SECURITY;
UPDATE ensemble.owner_attention a
 SET source_id=CASE WHEN coalesce((m.data->>'withheldThrough')::int >= (m.data->>'revision')::int,false)
      OR m.data ? 'verifies' THEN '' ELSE coalesce(m.data->>'snapshot','') END
 FROM ensemble.missions m
 WHERE (a.tenant,a.space,a.mission)=(m.tenant,m.space,m.id)
   AND coalesce(m.data->>'snapshot','')<>'';
ALTER TABLE ensemble.missions FORCE ROW LEVEL SECURITY;
ALTER TABLE ensemble.owner_attention FORCE ROW LEVEL SECURITY;
GRANT UPDATE(source_id) ON ensemble.owner_attention TO ensemble_runtime;

CREATE OR REPLACE FUNCTION ensemble.attention_mission() RETURNS trigger LANGUAGE plpgsql
 SET search_path = pg_catalog, ensemble AS $$
DECLARE
 visible_source text := CASE WHEN coalesce((NEW.data->>'withheldThrough')::int >= (NEW.data->>'revision')::int,false)
      OR NEW.data ? 'verifies' THEN '' ELSE coalesce(NEW.data->>'snapshot','') END;
BEGIN
 IF TG_OP='INSERT' THEN
   INSERT INTO ensemble.owner_attention(tenant,space,mission,owner_id,opened_at,state,source_id)
    VALUES (NEW.tenant,NEW.space,NEW.id,coalesce(NEW.data->>'owner',''),
       coalesce((NEW.data->>'created')::timestamptz,now()),coalesce(NEW.data->>'state',''),visible_source);
 ELSIF (OLD.data->>'owner',OLD.data->>'state',OLD.data->>'generation',OLD.data->>'revision',OLD.data->>'expires') IS NOT DISTINCT FROM
       (NEW.data->>'owner',NEW.data->>'state',NEW.data->>'generation',NEW.data->>'revision',NEW.data->>'expires') THEN
   -- Source-only changes must not affect deadlines.
   UPDATE ensemble.owner_attention SET source_id=visible_source
    WHERE (tenant,space,mission)=(NEW.tenant,NEW.space,NEW.id) AND source_id<>visible_source;
 ELSE
   UPDATE ensemble.owner_attention SET owner_id=coalesce(NEW.data->>'owner',''),state=coalesce(NEW.data->>'state',''),
      source_id=visible_source,
      due_at=CASE WHEN NEW.data->>'state' IN ('delivered','failed','archived','cancelled')
               OR (NEW.data->>'revision',NEW.data->>'generation',NEW.data->>'owner') IS DISTINCT FROM
                  (OLD.data->>'revision',OLD.data->>'generation',OLD.data->>'owner') THEN NULL
               WHEN due_at IS NOT NULL THEN least(due_at,(NEW.data->>'expires')::timestamptz) END
    WHERE (tenant,space,mission)=(NEW.tenant,NEW.space,NEW.id);
 END IF;
 RETURN NULL;
END $$;
DROP TRIGGER attention_change ON ensemble.missions;
CREATE TRIGGER attention_change AFTER UPDATE ON ensemble.missions FOR EACH ROW
 WHEN ((OLD.data->>'owner',OLD.data->>'state',OLD.data->>'generation',OLD.data->>'revision',OLD.data->>'expires',
        OLD.data->>'snapshot',OLD.data->>'withheldThrough',OLD.data ? 'verifies')
    IS DISTINCT FROM
       (NEW.data->>'owner',NEW.data->>'state',NEW.data->>'generation',NEW.data->>'revision',NEW.data->>'expires',
        NEW.data->>'snapshot',NEW.data->>'withheldThrough',NEW.data ? 'verifies'))
 EXECUTE FUNCTION ensemble.attention_mission();

CREATE INDEX mission_source ON ensemble.owner_attention(tenant,space,source_id,opened_at DESC,mission DESC)
 WHERE source_id<>'';

-- Project time values once. Text order on RFC 3339 values is ambiguous
-- across offsets and fractional precision. Touching a mission must not
-- move the stable start marker used to page through its history.
ALTER TABLE ensemble.missions ADD COLUMN touched_at timestamptz;
ALTER TABLE ensemble.missions NO FORCE ROW LEVEL SECURITY;
UPDATE ensemble.missions SET
 touched_at=coalesce((data->>'updated')::timestamptz,(data->>'created')::timestamptz,'epoch');
ALTER TABLE ensemble.missions FORCE ROW LEVEL SECURITY;
ALTER TABLE ensemble.missions ALTER COLUMN touched_at SET NOT NULL;

CREATE FUNCTION ensemble.mission_dates() RETURNS trigger LANGUAGE plpgsql
 SET search_path = pg_catalog, ensemble AS $$
BEGIN
 NEW.touched_at=coalesce((NEW.data->>'updated')::timestamptz,(NEW.data->>'created')::timestamptz,'epoch');
 RETURN NEW;
END $$;
CREATE TRIGGER mission_dates BEFORE INSERT OR UPDATE ON ensemble.missions
 FOR EACH ROW EXECUTE FUNCTION ensemble.mission_dates();

CREATE INDEX mission_recent ON ensemble.missions(tenant,space,touched_at DESC,id DESC);
-- The existing attention projection holds creation time and owner. Keep
-- order keys outside JSONB so RLS can use equality and range predicates.
CREATE INDEX mission_history ON ensemble.owner_attention(tenant,space,opened_at DESC,mission DESC);
CREATE INDEX mission_mine ON ensemble.owner_attention(tenant,space,owner_id,opened_at DESC,mission DESC);
CREATE INDEX mission_live ON ensemble.owner_attention(tenant,space,opened_at DESC,mission DESC)
 WHERE state IN ('running','publishing');
CREATE INDEX mission_my_live ON ensemble.owner_attention(tenant,space,owner_id,opened_at DESC,mission DESC)
 WHERE state IN ('running','publishing');

-- Offline, database-owner-only tombstones. A fresh database login must
-- never reactivate an old worker or take over a retired billing identity.
-- No principal names, workspace names, product content or case text here.
CREATE INDEX retirement_events ON isa.events(tenant,space,seq DESC)
 WHERE data->>'kind' IN ('retirement.requested','retirement.withdrawn');

CREATE TABLE isa.retired_ids (
  kind text NOT NULL CHECK (kind IN ('scope','login','account','key')),
  value text NOT NULL CHECK (value ~ '^[0-9a-f]{64}$'),
  seal text NOT NULL CHECK (seal ~ '^[0-9a-f]{64}$'),
  retired_at timestamptz NOT NULL DEFAULT statement_timestamp(),
  PRIMARY KEY(kind,value)
);
ALTER TABLE isa.retired_ids ENABLE ROW LEVEL SECURITY;
REVOKE ALL ON isa.retired_ids FROM PUBLIC,isa_runtime;

-- Identifiers cannot contain a colon. Use separate namespaces even for
-- already-digested inputs and repeat this encoding in the offline query.
CREATE FUNCTION isa.reject_retired() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER
 SET search_path = pg_catalog, pg_temp AS $$
DECLARE domain_name text; identifier text;
BEGIN
  IF TG_TABLE_SCHEMA <> 'isa' THEN RAISE EXCEPTION 'Invalid guard'; END IF;
  CASE TG_TABLE_NAME
    WHEN 'workspaces' THEN domain_name:='scope'; identifier:=NEW.tenant || ':' || NEW.space;
    WHEN 'pool_logins' THEN domain_name:='login'; identifier:=NEW.principal::text;
    WHEN 'provider_accounts' THEN domain_name:='account'; identifier:=NEW.account;
    WHEN 'provider_keys' THEN domain_name:='key'; identifier:=NEW.credential;
    ELSE RAISE EXCEPTION 'Invalid guard';
  END CASE;
  IF EXISTS(SELECT FROM isa.retired_ids r
       WHERE r.kind=domain_name AND r.value=encode(sha256(convert_to(identifier,'UTF8')),'hex')) THEN
    RAISE EXCEPTION 'A retired identifier cannot be reused' USING ERRCODE='23514';
  END IF;
  RETURN NEW;
END $$;
REVOKE ALL ON FUNCTION isa.reject_retired() FROM PUBLIC,isa_runtime;
CREATE TRIGGER reject_retired BEFORE INSERT OR UPDATE OF tenant,space ON isa.workspaces
 FOR EACH ROW EXECUTE FUNCTION isa.reject_retired();
CREATE TRIGGER reject_retired BEFORE INSERT OR UPDATE OF principal ON isa.pool_logins
 FOR EACH ROW EXECUTE FUNCTION isa.reject_retired();
CREATE TRIGGER reject_retired BEFORE INSERT OR UPDATE OF account ON isa.provider_accounts
 FOR EACH ROW EXECUTE FUNCTION isa.reject_retired();
CREATE TRIGGER reject_retired BEFORE INSERT OR UPDATE OF credential ON isa.provider_keys
 FOR EACH ROW EXECUTE FUNCTION isa.reject_retired();

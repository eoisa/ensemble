-- Map a host-formatted tool result to the approved model requests that
-- included it. No content or counts are copied. At read time the original
-- receipt must still match the whole result, exact hash and byte length.
CREATE TABLE ensemble.tool_inclusions (
 tenant text NOT NULL,
 space text NOT NULL,
 artifact text NOT NULL,
 attempt text NOT NULL,
 PRIMARY KEY (tenant,space,artifact,attempt),
 FOREIGN KEY (tenant,space,artifact) REFERENCES ensemble.artifacts,
 FOREIGN KEY (tenant,space,attempt) REFERENCES ensemble.model_requests
);

-- Populate pre-existing receipts inside this exclusive upgrade transaction.
ALTER TABLE ensemble.model_requests NO FORCE ROW LEVEL SECURITY;
INSERT INTO ensemble.tool_inclusions
 SELECT r.tenant,r.space,row->>'artifact',r.id
 FROM ensemble.model_requests r CROSS JOIN LATERAL
   jsonb_array_elements(r.data->'tools') row
 WHERE r.data?'tools';
ALTER TABLE ensemble.model_requests FORCE ROW LEVEL SECURITY;

ALTER TABLE ensemble.tool_inclusions ENABLE ROW LEVEL SECURITY;
ALTER TABLE ensemble.tool_inclusions FORCE ROW LEVEL SECURITY;
CREATE POLICY workspace_boundary ON ensemble.tool_inclusions
 USING (tenant=current_setting('ensemble.tenant', true) AND space=current_setting('ensemble.space', true))
 WITH CHECK (tenant=current_setting('ensemble.tenant', true) AND space=current_setting('ensemble.space', true));
CREATE POLICY pool_boundary ON ensemble.tool_inclusions AS RESTRICTIVE TO ensemble_runtime
 USING (session_user='ensemble_runtime' OR (tenant,space) IN (SELECT tenant,space FROM ensemble.pool_logins))
 WITH CHECK (session_user='ensemble_runtime' OR (tenant,space) IN (SELECT tenant,space FROM ensemble.pool_logins));
GRANT SELECT, INSERT ON ensemble.tool_inclusions TO ensemble_runtime;

CREATE FUNCTION ensemble.link_tool_reads() RETURNS trigger LANGUAGE plpgsql
 SECURITY INVOKER SET search_path=pg_catalog AS $$
BEGIN
 INSERT INTO ensemble.tool_inclusions(tenant,space,artifact,attempt)
 SELECT NEW.tenant,NEW.space,part->>'artifact',NEW.id
   FROM jsonb_array_elements(NEW.data->'tools') part;
 RETURN NEW;
END $$;
CREATE TRIGGER tool_receipts AFTER INSERT ON ensemble.model_requests
 FOR EACH ROW WHEN (NEW.data ? 'tools') EXECUTE FUNCTION ensemble.link_tool_reads();

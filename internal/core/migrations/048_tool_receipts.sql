-- Map a host-formatted tool result to the approved model requests that
-- included it. No content or counts are copied. At read time the original
-- receipt must still match the whole result, exact hash and byte length.
CREATE TABLE isa.tool_inclusions (
 tenant text NOT NULL,
 space text NOT NULL,
 artifact text NOT NULL,
 attempt text NOT NULL,
 PRIMARY KEY (tenant,space,artifact,attempt),
 FOREIGN KEY (tenant,space,artifact) REFERENCES isa.artifacts,
 FOREIGN KEY (tenant,space,attempt) REFERENCES isa.model_requests
);

-- Populate pre-existing receipts inside this exclusive upgrade transaction.
ALTER TABLE isa.model_requests NO FORCE ROW LEVEL SECURITY;
INSERT INTO isa.tool_inclusions
 SELECT r.tenant,r.space,row->>'artifact',r.id
 FROM isa.model_requests r CROSS JOIN LATERAL
   jsonb_array_elements(r.data->'tools') row
 WHERE r.data?'tools';
ALTER TABLE isa.model_requests FORCE ROW LEVEL SECURITY;

ALTER TABLE isa.tool_inclusions ENABLE ROW LEVEL SECURITY;
ALTER TABLE isa.tool_inclusions FORCE ROW LEVEL SECURITY;
CREATE POLICY workspace_boundary ON isa.tool_inclusions
 USING (tenant=current_setting('isa.tenant', true) AND space=current_setting('isa.space', true))
 WITH CHECK (tenant=current_setting('isa.tenant', true) AND space=current_setting('isa.space', true));
CREATE POLICY pool_boundary ON isa.tool_inclusions AS RESTRICTIVE TO isa_runtime
 USING (session_user='isa_runtime' OR (tenant,space) IN (SELECT tenant,space FROM isa.pool_logins))
 WITH CHECK (session_user='isa_runtime' OR (tenant,space) IN (SELECT tenant,space FROM isa.pool_logins));
GRANT SELECT, INSERT ON isa.tool_inclusions TO isa_runtime;

CREATE FUNCTION isa.link_tool_reads() RETURNS trigger LANGUAGE plpgsql
 SECURITY INVOKER SET search_path=pg_catalog AS $$
BEGIN
 INSERT INTO isa.tool_inclusions(tenant,space,artifact,attempt)
 SELECT NEW.tenant,NEW.space,part->>'artifact',NEW.id
   FROM jsonb_array_elements(NEW.data->'tools') part;
 RETURN NEW;
END $$;
CREATE TRIGGER tool_receipts AFTER INSERT ON isa.model_requests
 FOR EACH ROW WHEN (NEW.data ? 'tools') EXECUTE FUNCTION isa.link_tool_reads();

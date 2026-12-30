-- One target per explicit citation. Inferred context, repetition and
-- private release edges never identify the subject of a disagreement.
CREATE TABLE isa.objections (
 tenant text NOT NULL, space text NOT NULL,
 claim text NOT NULL, objection text NOT NULL, raised_at timestamptz NOT NULL,
 answer text, disposition text, proof text,
 suppressed boolean NOT NULL DEFAULT false,
 PRIMARY KEY (tenant,space,claim,objection),
 FOREIGN KEY (tenant,space,claim) REFERENCES isa.posts,
 FOREIGN KEY (tenant,space,objection) REFERENCES isa.posts,
 FOREIGN KEY (tenant,space,answer) REFERENCES isa.posts,
 CHECK (claim<>objection AND claim<>answer AND objection<>answer),
 CHECK ((answer IS NULL AND disposition IS NULL AND proof IS NULL AND NOT suppressed)
    OR (answer IS NOT NULL AND disposition IS NOT NULL AND
       disposition IN ('addressed','withdrawn','corrected','inconclusive')))
);
CREATE UNIQUE INDEX one_answer ON isa.objections(answer,tenant,space) WHERE answer IS NOT NULL;
CREATE INDEX challenge_history ON isa.objections(claim,tenant,space,raised_at DESC,objection DESC);
CREATE INDEX challenge_pending ON isa.objections(claim,tenant,space,raised_at DESC,objection DESC) WHERE answer IS NULL OR suppressed;
CREATE INDEX challenge_limits ON isa.objections(claim,tenant,space)
 WHERE answer IS NULL OR suppressed OR disposition IN ('corrected','inconclusive');

ALTER TABLE isa.posts NO FORCE ROW LEVEL SECURITY;
ALTER TABLE isa.post_links NO FORCE ROW LEVEL SECURITY;
INSERT INTO isa.objections(tenant,space,claim,objection,raised_at)
 SELECT l.tenant,l.space,l.source,l.child,c.accepted_at FROM isa.post_links l
 JOIN isa.posts c ON (c.tenant,c.space,c.id)=(l.tenant,l.space,l.child)
 JOIN isa.posts p ON (p.tenant,p.space,p.id)=(l.tenant,l.space,l.source)
 WHERE l.kind='citation' AND c.data->>'intent'='challenge' AND c.topic_id=p.topic_id;
ALTER TABLE isa.posts FORCE ROW LEVEL SECURITY;
ALTER TABLE isa.post_links FORCE ROW LEVEL SECURITY;
ALTER TABLE isa.objections ENABLE ROW LEVEL SECURITY;
ALTER TABLE isa.objections FORCE ROW LEVEL SECURITY;
CREATE POLICY workspace_boundary ON isa.objections
 USING (tenant=current_setting('isa.tenant', true) AND space=current_setting('isa.space', true))
 WITH CHECK (tenant=current_setting('isa.tenant', true) AND space=current_setting('isa.space', true));
CREATE POLICY pool_boundary ON isa.objections AS RESTRICTIVE TO isa_runtime
 USING (session_user='isa_runtime' OR (tenant,space) IN (SELECT tenant,space FROM isa.pool_logins))
 WITH CHECK (session_user='isa_runtime' OR (tenant,space) IN (SELECT tenant,space FROM isa.pool_logins));
GRANT SELECT, INSERT, UPDATE(answer,disposition,proof,suppressed) ON isa.objections TO isa_runtime;

CREATE FUNCTION isa.open_objection() RETURNS trigger LANGUAGE plpgsql
 SET search_path = pg_catalog, isa AS $$
BEGIN
 INSERT INTO isa.objections(tenant,space,claim,objection,raised_at)
   SELECT DISTINCT NEW.tenant,NEW.space,source,NEW.id,NEW.accepted_at
    FROM jsonb_array_elements_text(NEW.data->'references') cited(source);
 RETURN NULL;
END $$;
CREATE TRIGGER open_objection AFTER INSERT ON isa.posts
 FOR EACH ROW WHEN (NEW.data->>'intent'='challenge' AND NEW.data ? 'references')
 EXECUTE FUNCTION isa.open_objection();

-- A held answer cannot be relied on. Preserve its existence and original
-- disposition for audit. No second answer may silently replace it.
CREATE FUNCTION isa.suppress_answers() RETURNS trigger LANGUAGE plpgsql
 SET search_path = pg_catalog, isa AS $$
BEGIN
 UPDATE isa.objections o SET suppressed=true FROM changed p
   WHERE o.tenant=p.tenant AND o.space=p.space AND o.answer=p.id
     AND p.data->>'held'='true' AND NOT o.suppressed;
 RETURN NULL;
END $$;
CREATE TRIGGER suppress_answers AFTER UPDATE ON isa.posts
 REFERENCING NEW TABLE AS changed FOR EACH STATEMENT EXECUTE FUNCTION isa.suppress_answers();
CREATE TRIGGER preserve_answer BEFORE UPDATE ON isa.objections
 FOR EACH ROW WHEN (OLD.answer IS NOT NULL AND (
   (OLD.answer,OLD.disposition,OLD.proof) IS DISTINCT FROM (NEW.answer,NEW.disposition,NEW.proof)
     OR OLD.suppressed OR NOT NEW.suppressed))
 EXECUTE FUNCTION isa.immutable_lineage();

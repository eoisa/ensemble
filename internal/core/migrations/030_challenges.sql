-- One target per explicit citation. Inferred context, repetition and
-- private release edges never identify the subject of a disagreement.
CREATE TABLE ensemble.objections (
 tenant text NOT NULL, space text NOT NULL,
 claim text NOT NULL, objection text NOT NULL, raised_at timestamptz NOT NULL,
 answer text, disposition text, proof text,
 suppressed boolean NOT NULL DEFAULT false,
 PRIMARY KEY (tenant,space,claim,objection),
 FOREIGN KEY (tenant,space,claim) REFERENCES ensemble.posts,
 FOREIGN KEY (tenant,space,objection) REFERENCES ensemble.posts,
 FOREIGN KEY (tenant,space,answer) REFERENCES ensemble.posts,
 CHECK (claim<>objection AND claim<>answer AND objection<>answer),
 CHECK ((answer IS NULL AND disposition IS NULL AND proof IS NULL AND NOT suppressed)
    OR (answer IS NOT NULL AND disposition IS NOT NULL AND
       disposition IN ('addressed','withdrawn','corrected','inconclusive')))
);
CREATE UNIQUE INDEX one_answer ON ensemble.objections(answer,tenant,space) WHERE answer IS NOT NULL;
CREATE INDEX challenge_history ON ensemble.objections(claim,tenant,space,raised_at DESC,objection DESC);
CREATE INDEX challenge_pending ON ensemble.objections(claim,tenant,space,raised_at DESC,objection DESC) WHERE answer IS NULL OR suppressed;
CREATE INDEX challenge_limits ON ensemble.objections(claim,tenant,space)
 WHERE answer IS NULL OR suppressed OR disposition IN ('corrected','inconclusive');

ALTER TABLE ensemble.posts NO FORCE ROW LEVEL SECURITY;
ALTER TABLE ensemble.post_links NO FORCE ROW LEVEL SECURITY;
INSERT INTO ensemble.objections(tenant,space,claim,objection,raised_at)
 SELECT l.tenant,l.space,l.source,l.child,c.accepted_at FROM ensemble.post_links l
 JOIN ensemble.posts c ON (c.tenant,c.space,c.id)=(l.tenant,l.space,l.child)
 JOIN ensemble.posts p ON (p.tenant,p.space,p.id)=(l.tenant,l.space,l.source)
 WHERE l.kind='citation' AND c.data->>'intent'='challenge' AND c.topic_id=p.topic_id;
ALTER TABLE ensemble.posts FORCE ROW LEVEL SECURITY;
ALTER TABLE ensemble.post_links FORCE ROW LEVEL SECURITY;
ALTER TABLE ensemble.objections ENABLE ROW LEVEL SECURITY;
ALTER TABLE ensemble.objections FORCE ROW LEVEL SECURITY;
CREATE POLICY workspace_boundary ON ensemble.objections
 USING (tenant=current_setting('ensemble.tenant', true) AND space=current_setting('ensemble.space', true))
 WITH CHECK (tenant=current_setting('ensemble.tenant', true) AND space=current_setting('ensemble.space', true));
CREATE POLICY pool_boundary ON ensemble.objections AS RESTRICTIVE TO ensemble_runtime
 USING (session_user='ensemble_runtime' OR (tenant,space) IN (SELECT tenant,space FROM ensemble.pool_logins))
 WITH CHECK (session_user='ensemble_runtime' OR (tenant,space) IN (SELECT tenant,space FROM ensemble.pool_logins));
GRANT SELECT, INSERT, UPDATE(answer,disposition,proof,suppressed) ON ensemble.objections TO ensemble_runtime;

CREATE FUNCTION ensemble.open_objection() RETURNS trigger LANGUAGE plpgsql
 SET search_path = pg_catalog, ensemble AS $$
BEGIN
 INSERT INTO ensemble.objections(tenant,space,claim,objection,raised_at)
   SELECT DISTINCT NEW.tenant,NEW.space,source,NEW.id,NEW.accepted_at
    FROM jsonb_array_elements_text(NEW.data->'references') cited(source);
 RETURN NULL;
END $$;
CREATE TRIGGER open_objection AFTER INSERT ON ensemble.posts
 FOR EACH ROW WHEN (NEW.data->>'intent'='challenge' AND NEW.data ? 'references')
 EXECUTE FUNCTION ensemble.open_objection();

-- A held answer cannot be relied on. Preserve its existence and original
-- disposition for audit. No second answer may silently replace it.
CREATE FUNCTION ensemble.suppress_answers() RETURNS trigger LANGUAGE plpgsql
 SET search_path = pg_catalog, ensemble AS $$
BEGIN
 UPDATE ensemble.objections o SET suppressed=true FROM changed p
   WHERE o.tenant=p.tenant AND o.space=p.space AND o.answer=p.id
     AND p.data->>'held'='true' AND NOT o.suppressed;
 RETURN NULL;
END $$;
CREATE TRIGGER suppress_answers AFTER UPDATE ON ensemble.posts
 REFERENCING NEW TABLE AS changed FOR EACH STATEMENT EXECUTE FUNCTION ensemble.suppress_answers();
CREATE TRIGGER preserve_answer BEFORE UPDATE ON ensemble.objections
 FOR EACH ROW WHEN (OLD.answer IS NOT NULL AND (
   (OLD.answer,OLD.disposition,OLD.proof) IS DISTINCT FROM (NEW.answer,NEW.disposition,NEW.proof)
     OR OLD.suppressed OR NOT NEW.suppressed))
 EXECUTE FUNCTION ensemble.immutable_lineage();

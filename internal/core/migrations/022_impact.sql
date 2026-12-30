-- Directed dependencies. A public inspection can only walk forwards from
-- its own source. A restricted summary's origin never appears on that post.
CREATE TABLE isa.post_links (
 tenant text NOT NULL, space text NOT NULL, source text NOT NULL, child text NOT NULL,
 topic text NOT NULL,
 kind text NOT NULL CHECK (kind IN ('citation','context','release')),
 PRIMARY KEY (tenant,space,source,child,kind),
 FOREIGN KEY (tenant,space,source) REFERENCES isa.posts,
 FOREIGN KEY (tenant,space,child) REFERENCES isa.posts,
 FOREIGN KEY (tenant,space,topic) REFERENCES isa.threads,
 CHECK(source<>child)
);

-- Store the distinct revisions that received each context. Keep the actual
-- grants and direct input lists on the original immutable attempt records.
CREATE TABLE isa.post_consumers (
 tenant text NOT NULL, space text NOT NULL, source text NOT NULL, mission text NOT NULL,
 revision int NOT NULL CHECK(revision>0),
 PRIMARY KEY (tenant,space,source,mission,revision),
 FOREIGN KEY (tenant,space,source) REFERENCES isa.posts,
 FOREIGN KEY (tenant,space,mission) REFERENCES isa.missions
);
ALTER TABLE isa.posts NO FORCE ROW LEVEL SECURITY;
ALTER TABLE isa.releases NO FORCE ROW LEVEL SECURITY;
ALTER TABLE isa.exposures NO FORCE ROW LEVEL SECURITY;
ALTER TABLE isa.tasks NO FORCE ROW LEVEL SECURITY;
ALTER TABLE isa.missions NO FORCE ROW LEVEL SECURITY;
DROP INDEX isa.exposure_mission;
ALTER TABLE isa.exposures
 ADD COLUMN for_mission text GENERATED ALWAYS AS (data->>'mission') STORED,
 ADD COLUMN for_revision int GENERATED ALWAYS AS (nullif((data->>'revision')::int,0)) STORED;
CREATE INDEX exposure_mission ON isa.exposures(for_mission,tenant,space,for_revision,id);

INSERT INTO isa.post_links
 SELECT tenant,space,jsonb_array_elements_text(data->'references'),id,data->>'thread','citation' FROM isa.posts
 UNION SELECT tenant,space,jsonb_array_elements_text(data->'derived'),id,data->>'thread','context' FROM isa.posts
 UNION SELECT tenant,space,source_id,output_id,target_id,'release' FROM isa.releases WHERE output_id IS NOT NULL;
INSERT INTO isa.post_consumers
 SELECT DISTINCT e.tenant,e.space,jsonb_array_elements_text(nullif(e.data->'sources','null'::jsonb)),
    e.for_mission,coalesce(e.for_revision,t.task_revision)
 FROM isa.exposures e LEFT JOIN isa.tasks t ON e.for_revision IS NULL
   AND (t.tenant,t.space,t.id)=(e.tenant,e.space,e.data->>'task')
 WHERE e.for_mission<>''
 UNION SELECT tenant,space,jsonb_array_elements_text(nullif(data->'context','null'::jsonb)),id,(data->>'revision')::int
 FROM isa.missions;

ALTER TABLE isa.posts FORCE ROW LEVEL SECURITY;
ALTER TABLE isa.releases FORCE ROW LEVEL SECURITY;
ALTER TABLE isa.exposures FORCE ROW LEVEL SECURITY;
ALTER TABLE isa.tasks FORCE ROW LEVEL SECURITY;
ALTER TABLE isa.missions FORCE ROW LEVEL SECURITY;
ALTER TABLE isa.post_links ENABLE ROW LEVEL SECURITY;
ALTER TABLE isa.post_links FORCE ROW LEVEL SECURITY;
CREATE POLICY workspace_boundary ON isa.post_links
 USING (tenant=current_setting('isa.tenant', true) AND space=current_setting('isa.space', true))
 WITH CHECK (tenant=current_setting('isa.tenant', true) AND space=current_setting('isa.space', true));
ALTER TABLE isa.post_consumers ENABLE ROW LEVEL SECURITY;
ALTER TABLE isa.post_consumers FORCE ROW LEVEL SECURITY;
CREATE POLICY workspace_boundary ON isa.post_consumers
 USING (tenant=current_setting('isa.tenant', true) AND space=current_setting('isa.space', true))
 WITH CHECK (tenant=current_setting('isa.tenant', true) AND space=current_setting('isa.space', true));
GRANT SELECT, INSERT ON isa.post_links, isa.post_consumers TO isa_runtime;

CREATE FUNCTION isa.link_post() RETURNS trigger LANGUAGE plpgsql
 SET search_path = pg_catalog, isa AS $$
BEGIN
 INSERT INTO isa.post_links
  SELECT NEW.tenant,NEW.space,jsonb_array_elements_text(NEW.data->'references'),NEW.id,NEW.data->>'thread','citation'
  UNION SELECT NEW.tenant,NEW.space,jsonb_array_elements_text(NEW.data->'derived'),NEW.id,NEW.data->>'thread','context';
 RETURN NULL;
END $$;
CREATE TRIGGER link_post AFTER INSERT ON isa.posts
 FOR EACH ROW WHEN (NEW.data ? 'references' OR NEW.data ? 'derived') EXECUTE FUNCTION isa.link_post();

CREATE FUNCTION isa.link_release() RETURNS trigger LANGUAGE plpgsql
 SET search_path = pg_catalog, isa AS $$
BEGIN
 INSERT INTO isa.post_links VALUES (NEW.tenant,NEW.space,NEW.source_id,NEW.output_id,NEW.target_id,'release')
 ON CONFLICT DO NOTHING;
 RETURN NULL;
END $$;
CREATE TRIGGER link_release AFTER INSERT OR UPDATE ON isa.releases
 FOR EACH ROW WHEN (NEW.output_id IS NOT NULL) EXECUTE FUNCTION isa.link_release();

CREATE FUNCTION isa.link_consumers() RETURNS trigger LANGUAGE plpgsql
 SET search_path = pg_catalog, isa AS $$
BEGIN
 IF EXISTS(SELECT 1 FROM issued WHERE jsonb_typeof(data->'sources')='array' AND for_mission<>'') THEN
   INSERT INTO isa.post_consumers
     SELECT DISTINCT tenant,space,jsonb_array_elements_text(nullif(data->'sources','null'::jsonb)),for_mission,for_revision
     FROM issued WHERE for_mission<>''
   ON CONFLICT DO NOTHING;
 END IF;
 RETURN NULL;
END $$;
CREATE TRIGGER link_consumers AFTER INSERT ON isa.exposures
 REFERENCING NEW TABLE AS issued FOR EACH STATEMENT EXECUTE FUNCTION isa.link_consumers();

-- Holds, promotions and member changes remain legal. A later edit must
-- never move a post to another audience or detach an approved summary from
-- the source that justified it. Correct a finding with a new post.
CREATE FUNCTION isa.immutable_lineage() RETURNS trigger LANGUAGE plpgsql
 SET search_path = pg_catalog, isa AS $$
BEGIN
 RAISE EXCEPTION 'immutable forum dependency';
END $$;
CREATE TRIGGER keep_post_lineage BEFORE UPDATE ON isa.posts
 FOR EACH ROW WHEN (
  (OLD.data->'thread',OLD.data->'references',OLD.data->'derived',OLD.data->'text')
   IS DISTINCT FROM
  (NEW.data->'thread',NEW.data->'references',NEW.data->'derived',NEW.data->'text'))
 EXECUTE FUNCTION isa.immutable_lineage();
CREATE TRIGGER keep_thread_visibility BEFORE UPDATE ON isa.threads
 FOR EACH ROW WHEN (OLD.data->'private' IS DISTINCT FROM NEW.data->'private')
 EXECUTE FUNCTION isa.immutable_lineage();
CREATE TRIGGER keep_approved_release BEFORE UPDATE ON isa.releases
 FOR EACH ROW WHEN (OLD.data->>'state'='approved' AND OLD.data IS DISTINCT FROM NEW.data)
 EXECUTE FUNCTION isa.immutable_lineage();
